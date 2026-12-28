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
	mux.HandleFunc("POST /api/campaigns/{id}/generate", s.generate)
	mux.HandleFunc("GET /api/campaigns", s.recent)
	mux.HandleFunc("GET /api/campaigns/{id}", s.show)
	mux.HandleFunc("PATCH /api/campaigns/{id}", handle(s.quick, s.edit))
	mux.HandleFunc("POST /api/campaigns/{id}/approve", handle(s.quick, s.approve))
	mux.HandleFunc("GET /metrics", s.metrics)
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

// show kampanyanın güncel halini döner. Sayfa açılırken, "Yenile"de ve gönderim sürerken
// saniyede bir istenir.
func (s *Server) show(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.quick(r.Context())
	defer cancel()
	view, err := s.load(ctx, r)
	if err != nil {
		fail(w, err)
		return
	}
	write(w, http.StatusOK, view)
}

// recent, açılış sayfasındaki "Son kampanyalar" listesidir.
func (s *Server) recent(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.quick(r.Context())
	defer cancel()
	campaigns, err := campaign.ListRecent(ctx, s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"campaigns": campaigns})
}

func (s *Server) load(ctx context.Context, r *http.Request) (campaign.View, error) {
	id, err := campaignID(r)
	if err != nil {
		return campaign.View{}, err
	}
	now, err := s.Now(ctx)
	if err != nil {
		return campaign.View{}, err
	}
	return campaign.Load(ctx, s.DB, id, now)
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

// campaignID adresteki numaradır. Adresinde numara olmayan yeni kampanyada 0'dır.
func campaignID(r *http.Request) (int64, error) {
	text := r.PathValue("id")
	if text == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, &campaign.Rejection{Code: campaign.NotFound, Message: "Kampanya bulunamadı"}
	}
	return id, nil
}

// read adresteki numarayı ve JSON gövdeyi okur; okuyamazsa hatayı kendi yazar. T, isteğin
// tipidir.
func read[T any](w http.ResponseWriter, r *http.Request) (id int64, request T, ok bool) {
	id, err := campaignID(r)
	if err != nil {
		fail(w, err)
		return 0, request, false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		write(w, http.StatusBadRequest, campaign.Rejection{Code: "bad_request", Message: "İstek okunamadı: " + err.Error()})
		return 0, request, false
	}
	return id, request, true
}

// handle tek cevaplı adreslerin ortak işidir: isteği okur, sonucu veya hatayı yazar.
func handle[T any](limited limit, action func(context.Context, int64, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, request, ok := read[T](w, r)
		if !ok {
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
	status, rejection := describe(err, briefAdvice)
	write(w, status, rejection)
}

// describe hatayı kullanıcıya gösterilecek hale çevirir; ayrıntı yalnızca loga yazılır.
// advice, Claude'un hatasında o aşamada ne yapılabileceğini söyler.
func describe(err error, advice map[llm.Problem]string) (int, *campaign.Rejection) {
	var failure *llm.Failure
	var rejection *campaign.Rejection
	switch {
	case errors.As(err, &failure):
		slog.Warn("LLM'den sonuç alınamadı", "tür", failure.Problem, "ayrıntı", failure.Detail, "hata", failure.Cause)
		return llmFailure(failure, advice)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		// Tarayıcı kapandı, api kapanıyor veya süre doldu.
		slog.Info("istek yarıda kesildi", "hata", err)
		return http.StatusServiceUnavailable, &campaign.Rejection{Code: "cancelled", Message: "İşlem yarıda kesildi, tekrar deneyin"}
	case !errors.As(err, &rejection):
		slog.Error("istek başarısız", "hata", err)
		return http.StatusInternalServerError, &campaign.Rejection{Code: "internal", Message: "Beklenmeyen bir hata oldu, tekrar deneyin"}
	}
	switch rejection.Code {
	case campaign.NotFound:
		return http.StatusNotFound, rejection
	case campaign.NotReady, campaign.BadInput, campaign.NeedsClarification:
		return http.StatusUnprocessableEntity, rejection
	}
	return http.StatusConflict, rejection
}

func llmFailure(f *llm.Failure, advice map[llm.Problem]string) (int, *campaign.Rejection) {
	message, ok := advice[f.Problem]
	if !ok {
		message = "Claude'un cevabı kullanılamadı, tekrar deneyin"
	}
	status := http.StatusBadGateway
	switch f.Problem {
	case llm.Refused, llm.Invalid:
		status = http.StatusUnprocessableEntity
	case llm.Unavailable:
		status, message = http.StatusServiceUnavailable, f.Detail
	case llm.Unauthorized, llm.MockLimit:
		message = f.Detail
	}
	return status, &campaign.Rejection{Code: campaign.Code("llm_" + f.Problem), Message: message}
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // tarayıcı eski sayıları saklayıp göstermesin
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("cevap yazılamadı", "hata", err)
	}
}
