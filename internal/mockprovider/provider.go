// Package mockprovider, gerçek SMS/email sağlayıcısını taklit eder (Karar 15). Uygulama
// onunla yalnızca HTTP üzerinden konuşur; kayıtlarına yalnızca testler bakar.
package mockprovider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
)

const (
	maxBody         = 64 << 10
	databaseTimeout = 5 * time.Second
)

// Message, istek gövdesidir. Subject yalnızca email'de kullanılır.
type Message struct {
	Channel string `json:"channel"`
	To      string `json:"to"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
}

// Provider, POST /v1/messages isteklerini karşılar.
type Provider struct {
	Now     func() time.Time // testler saati durdurabilsin diye
	db      *pgxpool.Pool
	plan    Plan
	limiter limiter
}

func New(db *pgxpool.Pool, plan Plan) *Provider {
	return &Provider{Now: time.Now, db: db, plan: plan, limiter: limiter{arrivals: map[string][]time.Time{}}}
}

// reply, istemciye gidecek ve kaydedilecek cevaptır.
type reply struct {
	status     int
	scope      string // 429'da: yalnızca bu mesaj mı, bütün hesap mı beklesin
	retryAfter string
	id         int64 // kabul numarası, tekrarlarda aynı kalır
	delay      time.Duration
	drop       bool
}

func (p *Provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	arrived := p.Now() // her şeyden önce: gecikme bu zamanı kaydırmasın

	key, message, err := read(w, r)
	if err != nil {
		write(w, reply{status: http.StatusBadRequest}, err.Error())
		return
	}

	// İstemci vazgeçince r.Context() iptal olur. İstek yine de gelmiştir, kaydı yarım kalmasın.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), databaseTimeout)
	defer cancel()
	answer, err := p.handle(ctx, key, message, arrived)
	if err != nil {
		// 503 değil: kayıt yazılmış olabilir, "kesin almadım" diyemeyiz.
		slog.Error("istek kaydedilemedi", "hata", err)
		write(w, reply{status: http.StatusInternalServerError}, "kayıt yazılamadı")
		return
	}

	// Buradan sonra kayıt kesinleşti; cevap ulaşmasa da mesaj kabul edilmiş olarak kalır.
	if answer.drop {
		panic(http.ErrAbortHandler) // Go'da bağlantıyı cevapsız kapatmanın yolu; process düşmez
	}
	if backoff.Sleep(r.Context(), answer.delay) != nil {
		return // istemci gitti
	}
	write(w, answer, "")
}

func read(w http.ResponseWriter, r *http.Request) (string, Message, error) {
	var m Message
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return "", m, errors.New("Idempotency-Key başlığı gerekli")
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&m); err != nil {
		return "", m, fmt.Errorf("JSON okunamadı: %w", err)
	}
	if m.Channel != "sms" && m.Channel != "email" {
		return "", m, fmt.Errorf("bilinmeyen kanal %q", m.Channel)
	}
	if m.To == "" || m.Body == "" {
		return "", m, errors.New("to ve body gerekli")
	}
	return key, m, nil
}

// handle cevabı seçer ve istekle birlikte kaydeder. Sıra önemlidir: önce hız sınırı,
// sonra kabul kaydı, en son planlı hata.
func (p *Provider) handle(ctx context.Context, key string, m Message, arrived time.Time) (reply, error) {
	hash, err := contentHash(m)
	if err != nil {
		return reply{}, err
	}
	allowed := p.limiter.allow(m.Channel, arrived)

	var answer reply
	err = pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		if allowed {
			answer, err = p.decide(ctx, tx, key, hash, m, arrived)
			if err != nil {
				return err
			}
		} else {
			answer = reply{status: http.StatusTooManyRequests, scope: "account", retryAfter: "1"}
		}
		status := &answer.status
		if answer.drop {
			status = nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO requests (idempotency_key, channel, content_hash, arrived_at, status, scope, retry_after)
			VALUES ($1, $2, $3, $4, $5, nullif($6, ''), nullif($7, ''))`,
			key, m.Channel, hash, arrived, status, answer.scope, answer.retryAfter)
		return err
	})
	return answer, err
}

func (p *Provider) decide(ctx context.Context, tx pgx.Tx, key, hash string, m Message, arrived time.Time) (reply, error) {
	// Aynı anahtarın istekleri sıraya girer; kilit transaction bitince kendiliğinden kalkar.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", key); err != nil {
		return reply{}, err
	}
	var (
		firstHash  *string
		acceptedID *int64
		attempt    int // hız sınırına takılanlar sayılmaz, yoksa planlı hata atlanırdı
	)
	err := tx.QueryRow(ctx, `SELECT
		(SELECT content_hash FROM requests WHERE idempotency_key = $1 ORDER BY id LIMIT 1),
		(SELECT id FROM accepted WHERE idempotency_key = $1),
		(SELECT count(*) FROM requests WHERE idempotency_key = $1 AND scope IS DISTINCT FROM 'account')`, key).
		Scan(&firstHash, &acceptedID, &attempt)
	if err != nil {
		return reply{}, err
	}

	if firstHash != nil && *firstHash != hash {
		return reply{status: http.StatusUnprocessableEntity}, nil
	}
	if acceptedID != nil {
		return reply{status: http.StatusOK, id: *acceptedID}, nil
	}

	planned := p.plan(m.Channel, m.To, attempt)
	switch planned.Status {
	case 0:
		answer := reply{status: http.StatusOK, delay: planned.Delay, drop: planned.Drop}
		err := tx.QueryRow(ctx, "INSERT INTO accepted (idempotency_key, accepted_at) VALUES ($1, $2) RETURNING id", key, arrived).
			Scan(&answer.id)
		return answer, err
	case http.StatusTooManyRequests:
		return reply{status: planned.Status, scope: "message", retryAfter: retryAfter(planned, arrived)}, nil
	default:
		return reply{status: planned.Status}, nil
	}
}

// contentHash, anahtarın aynı mesaj için kullanıldığını anlamaya yarar.
func contentHash(m Message) (string, error) {
	content, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), nil
}

// retryAfter başlığı iki biçimde yazar. HTTP tarihinde saniyenin kesri yoktur; yukarı
// yuvarlarız ki istemciye söylenenden kısa bir süre verilmesin.
func retryAfter(a Answer, now time.Time) string {
	if !a.AsDate {
		return strconv.Itoa(int(a.RetryAfter / time.Second))
	}
	return now.Add(a.RetryAfter + time.Second - 1).Truncate(time.Second).UTC().Format(http.TimeFormat)
}

func write(w http.ResponseWriter, answer reply, problem string) {
	body := map[string]any{}
	if answer.status == http.StatusOK {
		body["status"], body["id"] = "accepted", answer.id
	} else {
		if problem == "" {
			problem = http.StatusText(answer.status)
		}
		body["error"] = problem
	}
	if answer.scope != "" {
		body["scope"] = answer.scope
	}
	if answer.retryAfter != "" {
		w.Header().Set("Retry-After", answer.retryAfter)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(answer.status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("cevap yazılamadı", "hata", err)
	}
}
