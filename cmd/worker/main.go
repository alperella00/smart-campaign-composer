// worker, kuyruktaki mesajları gönderen servistir.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/provider"
	"smart-campaign-composer/internal/service"
	"smart-campaign-composer/internal/worker"
)

// perChannel, bir worker'da kanal başına aynı anda işlenen mesajdır (Karar 6).
const perChannel = 16

func main() {
	service.Main("worker", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		providerURL, err := service.Env("PROVIDER_URL")
		if err != nil {
			return err
		}
		name, err := os.Hostname() // Docker'da container kimliği: iki worker ayırt edilir
		if err != nil {
			return err
		}
		// Her goroutine'e bir bağlantı: bağlantı bekleyen mesaj sırasını kaçırırdı.
		pool, err := database.ConnectPool(ctx, url, backoff.Database, int32(perChannel*len(worker.Channels)))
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

		w := worker.Worker{
			DB: pool, Sender: provider.New(providerURL, provider.Timeout), Name: name,
			PerChannel: perChannel, Idle: time.Second, Retry: backoff.Message, Outage: backoff.Database,
		}
		slog.Info("worker hazır", "ad", name)
		w.Run(ctx)
		return <-served
	})
}
