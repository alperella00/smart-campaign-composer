// api, tarayıcının konuştuğu HTTP servisidir.
package main

import (
	"context"
	"net/http"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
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

		mux := http.NewServeMux()
		mux.Handle("/api/", api.New(pool).Handler())
		service.AddHealth(mux, pool)
		return service.Serve(ctx, ":8080", mux)
	})
}
