// Package api, tarayıcının konuştuğu HTTP adresleridir.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

const maxBody = 256 << 10

// Server'ın alanlarını testler değiştirebilir: başka bir gün, sahte Claude, kısa süreler.
type Server struct {
	DB  *pgxpool.Pool
	LLM llm.Model
	// Now, onayın ve sayımın hesaplandığı andır.
	Now func(ctx context.Context) (time.Time, error)
	// Running iptal olunca api kapanıyordur; süren üretim kesilir ve kilidi açılır.
	Running context.Context

	Timeout time.Duration
	// GenerationTimeout Claude'un 90 saniyesinden uzun, üretim kilidinden (2 dakika) kısadır.
	GenerationTimeout time.Duration
}

// New, saati veritabanından okuyan sunucuyu kurar.
func New(running context.Context, db *pgxpool.Pool, model llm.Model) *Server {
	return &Server{DB: db, LLM: model, Running: running, Timeout: 30 * time.Second, GenerationTimeout: 110 * time.Second,
		Now: func(ctx context.Context) (now time.Time, err error) {
			err = db.QueryRow(ctx, "SELECT now()").Scan(&now)
			return now, err
		}}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/campaigns", handle(s.generation, s.create))
	mux.HandleFunc("PUT /api/campaigns/{id}/brief", handle(s.generation, s.changeBrief))
	mux.HandleFunc("PATCH /api/campaigns/{id}", handle(s.quick, s.edit))
	mux.HandleFunc("POST /api/campaigns/{id}/approve", handle(s.quick, s.approve))
	return mux
}

// limit, isteğin ne zaman kesileceğini belirler.
type limit func(context.Context) (context.Context, context.CancelFunc)

func (s *Server) quick(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.Timeout)
}

// generation, Claude'u bekleyen adresler içindir. Diğer isteklerin aksine kapanışta
// bitmesi beklenmez, çünkü Docker api'ye yalnızca 10 saniye verir.
func (s *Server) generation(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, s.GenerationTimeout)
	stop := context.AfterFunc(s.Running, cancel)
	return ctx, func() { stop(); cancel() }
}

func (s *Server) edit(ctx context.Context, id int64, e campaign.Edit) (any, error) {
	return campaign.Update(ctx, s.DB, id, e)
}

type approveRequest struct {
	Version    int  `json:"version"`     // pazarlamacının gördüğü sürüm
	ConfirmAll bool `json:"confirm_all"` // kural herkesi seçiyorsa ayrıca istenir
}

func (s *Server) approve(ctx context.Context, id int64, r approveRequest) (any, error) {
	now, err := s.Now(ctx)
	if err != nil {
		return nil, err
	}
	return campaign.Approve(ctx, s.DB, id, r.Version, r.ConfirmAll, now)
}

// handle ortak işleri yapar: adresteki numarayı ve JSON gövdeyi okur, sonucu veya hatayı
// yazar. T, isteğin tipidir; her adres kendi tipini verir. Yeni kampanyada numara 0'dır.
func handle[T any](limited limit, action func(context.Context, int64, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id int64
		if text := r.PathValue("id"); text != "" {
			var err error
			if id, err = strconv.ParseInt(text, 10, 64); err != nil {
				fail(w, &campaign.Rejection{Code: campaign.NotFound, Message: "Kampanya bulunamadı"})
				return
			}
		}
		var request T
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			write(w, http.StatusBadRequest, campaign.Rejection{Code: "bad_request", Message: "İstek okunamadı: " + err.Error()})
			return
		}
		ctx, cancel := limited(r.Context())
		defer cancel()
		result, err := action(ctx, id, request)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, http.StatusOK, result)
	}
}

func fail(w http.ResponseWriter, err error) {
	var failure *llm.Failure
	if errors.As(err, &failure) {
		slog.Warn("Claude'dan sonuç alınamadı", "tür", failure.Problem, "ayrıntı", failure.Detail, "hata", failure.Cause)
		status, message := explain(failure)
		write(w, status, campaign.Rejection{Code: campaign.Code("llm_" + failure.Problem), Message: message})
		return
	}
	// Tarayıcı kapandı, api kapanıyor veya süre doldu.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		slog.Info("istek yarıda kesildi", "hata", err)
		write(w, http.StatusServiceUnavailable, campaign.Rejection{Code: "cancelled", Message: "İşlem yarıda kesildi, tekrar deneyin"})
		return
	}
	var rejection *campaign.Rejection
	if !errors.As(err, &rejection) {
		slog.Error("istek başarısız", "hata", err) // ayrıntı yalnızca loga
		write(w, http.StatusInternalServerError, campaign.Rejection{Code: "internal", Message: "Beklenmeyen bir hata oldu, tekrar deneyin"})
		return
	}
	status := http.StatusConflict
	switch rejection.Code {
	case campaign.NotFound:
		status = http.StatusNotFound
	case campaign.NotReady, campaign.BadInput, campaign.NeedsClarification:
		status = http.StatusUnprocessableEntity
	}
	write(w, status, rejection)
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("cevap yazılamadı", "hata", err)
	}
}
