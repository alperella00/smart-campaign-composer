// setup, diğer servislerden önce bir kez çalışan hazırlık adımıdır.
// Tabloları kurar ve sahte kullanıcıları yazar.
package main

import (
	"context"
	"log/slog"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/seed"
	"smart-campaign-composer/internal/service"
)

func main() {
	service.Job("setup", func(ctx context.Context) error {
		url, err := service.Env("DATABASE_URL")
		if err != nil {
			return err
		}
		pool, err := database.Connect(ctx, url, backoff.Database)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := migrations.Run(ctx, pool, migrations.Composer(), backoff.Database, seed.Load); err != nil {
			return err
		}
		slog.Info("hazırlık tamam")
		return nil
	})
}
