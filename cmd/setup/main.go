// setup, diğer servislerden önce bir kez çalışan hazırlık adımıdır.
// Tablolar ve sahte kullanıcılar Adım 2'de buraya eklenecek.
package main

import (
	"context"
	"log/slog"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/service"
)

func main() {
	service.Main("setup", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		pool, err := database.Connect(ctx, url, backoff.Database)
		if err != nil {
			return err
		}
		defer pool.Close()
		slog.Info("hazırlık tamam")
		return nil
	})
}
