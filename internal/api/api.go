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
)

const (
	maxBody        = 256 << 10
	requestTimeout = 30 * time.Second
)

// Server. Now, onay anını verir; testler başka bir güne geçebilsin diye değiştirilebilir.
type Server struct {
	DB  *pgxpool.Pool
	Now func(ctx context.Context) (time.Time, error)
}

// New, saati veritabanından okuyan sunucuyu kurar.
func New(db *pgxpool.Pool) *Server {
	return &Server{DB: db, Now: func(ctx context.Context) (now time.Time, err error) {
		err = db.QueryRow(ctx, "SELECT now()").Scan(&now)
		return now, err
	}}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/campaigns/{id}", handle(s.edit))
	mux.HandleFunc("POST /api/campaigns/{id}/approve", handle(s.approve))
	return mux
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
// yazar. T, isteğin tipidir; her adres kendi tipini verir.
func handle[T any](action func(context.Context, int64, T) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, &campaign.Rejection{Code: campaign.NotFound, Message: "Kampanya bulunamadı"})
			return
		}
		var request T
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			write(w, http.StatusBadRequest, campaign.Rejection{Code: "bad_request", Message: "İstek okunamadı: " + err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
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
	case campaign.NotReady, campaign.BadInput:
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
