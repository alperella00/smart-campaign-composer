// worker, kuyruktaki mesajları gönderen servistir.
// Gönderim döngüsü Adım 6'da eklenecek; şimdilik yalnızca veritabanını izler.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/service"
)

const idleInterval = time.Second

func main() {
	service.Main("worker", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		pool, err := database.Connect(ctx, url, backoff.Database)
		if err != nil {
			return err
		}
		defer pool.Close()

		// Sağlık kontrolü ayrı bir goroutine'de (Go'nun hafif eşzamanlı işi) çalışır.
		mux := http.NewServeMux()
		service.AddHealth(mux, pool)
		served := make(chan error, 1)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			served <- service.Serve(ctx, ":8080", mux)
			cancel()
		}()

		if err := loop(ctx, pool); err != nil && ctx.Err() == nil {
			return err
		}
		return <-served
	})
}

func loop(ctx context.Context, pool *pgxpool.Pool) error {
	slog.Info("worker hazır")
	for {
		if err := database.WaitReady(ctx, pool, backoff.Database); err != nil {
			return err
		}
		if err := backoff.Sleep(ctx, idleInterval); err != nil {
			return err
		}
	}
}
