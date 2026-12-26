// Package service, bütün servislerin ortak parçalarını tutar: ayar okuma,
// sağlık kontrolü ve düzgün kapanan HTTP sunucusu.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/database"
)

const shutdownTimeout = 10 * time.Second

// Main, servisin gövdesini çalıştırır. ctx, Docker "kapan" sinyali yolladığında iptal olur.
func Main(name string, run func(ctx context.Context) error) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)).With("servis", name))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("servis hatayla durdu", "hata", err)
		os.Exit(1)
	}
	slog.Info("servis kapandı")
}

// Env, zorunlu bir ortam değişkenini okur.
func Env(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("%s ortam değişkeni eksik", key)
	}
	return value, nil
}

// AddHealth iki kontrol ekler:
//   - /healthz: process ayakta mı?
//   - /readyz: veritabanına ulaşıp iş yapabiliyor mu?
func AddHealth(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeText(w, http.StatusOK, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := database.Ping(r.Context(), pool); err != nil {
			writeText(w, http.StatusServiceUnavailable, "veritabanına ulaşılamıyor")
			return
		}
		writeText(w, http.StatusOK, "ok")
	})
}

func writeText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	if _, err := fmt.Fprintln(w, text); err != nil {
		slog.Debug("cevap yazılamadı", "hata", err)
	}
}

// Serve, ctx iptal edilene kadar HTTP sunar, sonra süren isteklerin bitmesini bekler.
func Serve(ctx context.Context, addr string, handler http.Handler) error {
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("HTTP dinleniyor", "adres", addr)

	select {
	case err := <-failed:
		return fmt.Errorf("HTTP sunucusu durdu: %w", err)
	case <-ctx.Done():
	}

	// ctx iptal olduğu için kapanışa ayrı bir süre veriyoruz.
	closing, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return server.Shutdown(closing)
}
