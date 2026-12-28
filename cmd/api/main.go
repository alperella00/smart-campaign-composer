// api, tarayıcının konuştuğu HTTP servisidir.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/llm"
	"smart-campaign-composer/internal/service"
)

func main() {
	service.Main("api", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		pool, err := database.Connect(ctx, url, backoff.Database)
		if err != nil {
			return err
		}
		defer pool.Close()

		// Key hiçbir yere yazılmaz; loga yalnızca hangisinin seçildiği düşer.
		model := llm.Open(os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("ANTHROPIC_MODEL"))
		slog.Info("LLM seçildi", "model", model.Name())

		mux := http.NewServeMux()
		handler := api.New(ctx, pool, model).Handler()
		mux.Handle("/api/", handler)
		mux.Handle("/metrics", handler)
		mux.Handle("/", api.Web("/app/web")) // imajda derlenmiş ekran
		service.AddHealth(mux, pool)
		return service.Serve(ctx, ":8080", mux)
	})
}
