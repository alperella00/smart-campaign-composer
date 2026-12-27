// Package database, Postgres bağlantısını kurar ve kopmalara karşı dayanıklı tutar.
package database

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
)

const pingTimeout = 3 * time.Second

// Connect, veritabanı cevap verene kadar artan aralıklarla dener.
// Yalnızca adres bozuksa ya da ctx iptal edilirse hata döner; yani veritabanının
// kapalı olması process'i düşürmez.
func Connect(ctx context.Context, url string, policy backoff.Policy) (*pgxpool.Pool, error) {
	return ConnectPool(ctx, url, policy, 0)
}

// ConnectPool, havuzdaki en fazla bağlantı sayısını da alır. 0 ise pgx'in varsayılanı
// geçerlidir: işlemci sayısı, en az 4.
func ConnectPool(ctx context.Context, url string, policy backoff.Policy, maxConns int32) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("veritabanı ayarı okunamadı: %w", err)
	}
	if maxConns > 0 {
		config.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("veritabanı ayarı okunamadı: %w", err)
	}
	if err := WaitReady(ctx, pool, policy); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// WaitReady, veritabanı cevap verene kadar bekler. Çalışırken kopan bağlantı için de
// kullanılır; havuz (pool) yeni bağlantıyı kendisi açar.
func WaitReady(ctx context.Context, pool *pgxpool.Pool, policy backoff.Policy) error {
	for attempt := 0; ; attempt++ {
		err := Ping(ctx, pool)
		if err == nil {
			if attempt > 0 {
				slog.Info("veritabanına bağlanıldı", "başarısız_deneme", attempt)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		delay := policy.Delay(attempt)
		slog.Warn("veritabanına ulaşılamıyor, beklenecek", "bekleme", delay.String(), "hata", err)
		if err := backoff.Sleep(ctx, delay); err != nil {
			return err
		}
	}
}

// Ping, donmuş bir bağlantıda takılmamak için kendi süresiyle çalışır.
func Ping(ctx context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	return pool.Ping(ctx)
}
