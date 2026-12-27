// Package migrations, numaralı SQL dosyalarını sırayla ve birer kez uygular.
// Uygulanmış dosya değiştirilmez; her değişiklik yeni bir dosyadır (Karar 14).
package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
)

// SQL dosyaları derlenirken programın içine gömülür, imaja ayrıca kopyalanmaz.
//
//go:embed composer/*.sql mockprovider/*.sql
var embedded embed.FS

// Composer, uygulamanın kendi veritabanının dosyalarıdır.
func Composer() fs.FS { return folder("composer") }

// MockProvider, mock provider'ın kendi veritabanının dosyalarıdır.
func MockProvider() fs.FS { return folder("mockprovider") }

func folder(name string) fs.FS {
	files, err := fs.Sub(embedded, name)
	if err != nil {
		panic(err) // klasör derlemede gömülü, eksik olamaz
	}
	return files
}

const (
	// Aynı anda çalışan iki hazırlık bu numarada buluşur ve biri bekler.
	lockID = 14
	// Donmuş bir bağlantıda sonsuza kadar kalmamak için bir turun süre sınırı.
	attemptTimeout = 3 * time.Minute

	codeLockTimeout = "55P03"
)

// Başka bir hazırlığın bitmesi en fazla bu kadar beklenir.
var lockTimeout = time.Minute

// Run, eksik dosyaları uygular. Bağlantı koparsa bekleyip baştan dener; SQL hatasında
// durur, çünkü tekrar denemek onu düzeltmez. then (nil olabilir) tablolar hazır olunca,
// kilit bırakılmadan çalışır; sahte veri böylece iki kez yazılmaz.
func Run(ctx context.Context, pool *pgxpool.Pool, files fs.FS, policy backoff.Policy, then func(context.Context, *pgx.Conn) error) error {
	for attempt := 0; ; attempt++ {
		connectionLost, err := runOnce(ctx, pool, files, then)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !connectionLost {
			return err
		}
		delay := policy.Delay(attempt)
		slog.Warn("hazırlık sırasında bağlantı koptu, baştan denenecek", "bekleme", delay.String(), "hata", err)
		if err := backoff.Sleep(ctx, delay); err != nil {
			return err
		}
		if err := database.WaitReady(ctx, pool, policy); err != nil {
			return err
		}
	}
}

// runOnce bütün işi tek bağlantıda yapar. Kilit bağlantıya aittir: bağlantı
// kapanınca Postgres kilidi kendisi bırakır, process çökse bile.
func runOnce(ctx context.Context, pool *pgxpool.Pool, files fs.FS, then func(context.Context, *pgx.Conn) error) (connectionLost bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()

	pooled, err := pool.Acquire(ctx)
	if err != nil {
		return true, err
	}
	conn := pooled.Hijack() // havuza dönmesin, iş bitince kapansın
	defer func() {
		connectionLost = conn.IsClosed()
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	if err := lock(ctx, conn); err != nil {
		return false, err
	}
	if err := apply(ctx, conn, files); err != nil || then == nil {
		return false, err
	}
	return false, then(ctx, conn)
}

func lock(ctx context.Context, conn *pgx.Conn) error {
	timeout := fmt.Sprintf("%dms", lockTimeout.Milliseconds())
	if _, err := conn.Exec(ctx, "SELECT set_config('lock_timeout', $1, false)", timeout); err != nil {
		return err
	}
	_, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == codeLockTimeout {
		return fmt.Errorf("başka bir hazırlık %s içinde bitmedi: %w", lockTimeout, err)
	}
	return err
}

type migration struct{ name, checksum, sql string }

func apply(ctx context.Context, conn *pgx.Conn, files fs.FS) error {
	all, err := read(files)
	if err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name       text PRIMARY KEY,
		checksum   text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return err
	}
	rows, err := conn.Query(ctx, `SELECT name, checksum FROM schema_migrations ORDER BY name COLLATE "C"`)
	if err != nil {
		return err
	}
	applied, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m migration, err error) {
		err = row.Scan(&m.name, &m.checksum)
		return m, err
	})
	if err != nil {
		return err
	}

	// Uygulananlar, dosya listesinin başıyla birebir aynı olmalı. Değişen, silinen
	// veya araya sonradan eklenen dosya burada yakalanır.
	for i, done := range applied {
		if i >= len(all) || all[i].name != done.name {
			return fmt.Errorf("%s daha önce uygulanmış, ama dosya listesindeki yeri değişmiş", done.name)
		}
		if all[i].checksum != done.checksum {
			return fmt.Errorf("%s uygulandıktan sonra değiştirilmiş; değişikliği yeni bir dosyaya yaz", done.name)
		}
	}

	for _, m := range all[len(applied):] {
		// Tablolar ve "uygulandı" kaydı birlikte yazılır; hata olursa ikisi de kalmaz.
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, m.sql); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_migrations (name, checksum) VALUES ($1, $2)", m.name, m.checksum)
			return err
		})
		if err != nil {
			return fmt.Errorf("%s uygulanamadı: %w", m.name, err)
		}
		slog.Info("migration uygulandı", "dosya", m.name)
	}
	return nil
}

// read dosyaları ada göre sıralı döner; 0001, 0002 diye numaralamamızın nedeni budur.
func read(files fs.FS) ([]migration, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("hiç migration dosyası bulunamadı")
	}
	all := make([]migration, 0, len(names))
	for _, name := range names {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(content)
		all = append(all, migration{name, hex.EncodeToString(sum[:]), string(content)})
	}
	return all, nil
}
