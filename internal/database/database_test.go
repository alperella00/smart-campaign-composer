package database_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/service"
)

var fast = backoff.Policy{Base: 20 * time.Millisecond, Max: 100 * time.Millisecond}

// Her kullanıcı kendi veritabanına bağlanır, diğerininkinden reddedilir.
func TestUsersCannotReachEachOthersDatabase(t *testing.T) {
	app := dbtest.URL(t, "TEST_DATABASE_URL")
	mock := dbtest.URL(t, "TEST_MOCK_DATABASE_URL")

	for _, c := range []struct {
		name     string
		user     *url.URL
		database string
		allowed  bool
	}{
		{"uygulama kendi veritabanına", app, app.Path, true},
		{"mock kendi veritabanına", mock, mock.Path, true},
		{"mock composer'a", mock, app.Path, false},
		{"uygulama mock_provider'a", app, mock.Path, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			target := *c.user
			target.Path = c.database
			conn, err := pgx.Connect(t.Context(), target.String())
			if err == nil {
				defer func() { _ = conn.Close(context.Background()) }()
			}
			if c.allowed {
				if err != nil {
					t.Fatalf("bağlanamadı: %v", err)
				}
				return
			}
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Fatalf("hata = %v, beklenen 42501 (yetki yok)", err)
			}
		})
	}
}

// Veritabanı açılışta kapalıysa Connect çökmez, bekler. Çalışırken koparsa /readyz
// 503 döner, geri gelince kendiliğinden düzelir.
func TestSurvivesDatabaseOutage(t *testing.T) {
	target := dbtest.URL(t, "TEST_DATABASE_URL")
	proxy := dbtest.NewProxy(t, target.Host)
	target.Host = proxy.Addr

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	time.AfterFunc(300*time.Millisecond, func() { proxy.Start(t) })
	begin := time.Now()
	pool, err := database.Connect(ctx, target.String(), fast)
	if err != nil {
		t.Fatalf("veritabanı açılınca bağlanamadı: %v", err)
	}
	defer pool.Close()
	if waited := time.Since(begin); waited < 250*time.Millisecond {
		t.Fatalf("yalnızca %v bekledi; veritabanı o sırada kapalıydı", waited)
	}

	mux := http.NewServeMux()
	service.AddHealth(mux, pool)
	status := func(path string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code
	}

	if got := status("/readyz"); got != http.StatusOK {
		t.Fatalf("açıkken /readyz = %d", got)
	}
	proxy.Stop()
	if got := status("/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("kopukken /readyz = %d, beklenen 503", got)
	}
	if got := status("/healthz"); got != http.StatusOK {
		t.Fatalf("kopukken /healthz = %d, beklenen 200", got)
	}

	proxy.Start(t)
	if err := database.WaitReady(ctx, pool, fast); err != nil {
		t.Fatalf("geri gelince toparlanmadı: %v", err)
	}
	if got := status("/readyz"); got != http.StatusOK {
		t.Fatalf("geri gelince /readyz = %d", got)
	}
}

func TestConnectStopsWhenCancelled(t *testing.T) {
	target := dbtest.URL(t, "TEST_DATABASE_URL")
	target.Host = dbtest.NewProxy(t, target.Host).Addr // hiç açılmıyor

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := database.Connect(ctx, target.String(), fast); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hata = %v, beklenen DeadlineExceeded", err)
	}
}
