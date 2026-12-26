package database_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/database"
	"smart-campaign-composer/internal/service"
)

var fast = backoff.Policy{Base: 20 * time.Millisecond, Max: 100 * time.Millisecond}

func testURL(t *testing.T, key string) *url.URL {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		t.Fatalf("%s eksik; testleri `make test` ile çalıştır", key)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// Her kullanıcı kendi veritabanına bağlanır, diğerininkinden reddedilir.
func TestUsersCannotReachEachOthersDatabase(t *testing.T) {
	app := testURL(t, "TEST_DATABASE_URL")
	mock := testURL(t, "TEST_MOCK_DATABASE_URL")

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
	target := testURL(t, "TEST_DATABASE_URL")
	proxy := newProxy(t, target.Host)
	target.Host = proxy.addr

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	time.AfterFunc(300*time.Millisecond, func() { proxy.start(t) })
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
	proxy.stop()
	if got := status("/readyz"); got != http.StatusServiceUnavailable {
		t.Fatalf("kopukken /readyz = %d, beklenen 503", got)
	}
	if got := status("/healthz"); got != http.StatusOK {
		t.Fatalf("kopukken /healthz = %d, beklenen 200", got)
	}

	proxy.start(t)
	if err := database.WaitReady(ctx, pool, fast); err != nil {
		t.Fatalf("geri gelince toparlanmadı: %v", err)
	}
	if got := status("/readyz"); got != http.StatusOK {
		t.Fatalf("geri gelince /readyz = %d", got)
	}
}

func TestConnectStopsWhenCancelled(t *testing.T) {
	target := testURL(t, "TEST_DATABASE_URL")
	target.Host = newProxy(t, target.Host).addr // hiç açılmıyor

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := database.Connect(ctx, target.String(), fast); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hata = %v, beklenen DeadlineExceeded", err)
	}
}

// proxy, Postgres'in önünde durur; kapatıp açarak kesintiyi taklit ederiz.
type proxy struct {
	addr, target string
	mu           sync.Mutex
	listener     net.Listener
	conns        []net.Conn
}

func newProxy(t *testing.T, target string) *proxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close() // adresi ayırdık; start çağrılana kadar kapalı
	p := &proxy{addr: addr, target: target}
	t.Cleanup(p.stop)
	return p
}

func (p *proxy) start(t *testing.T) {
	l, err := net.Listen("tcp", p.addr)
	if err != nil {
		t.Errorf("proxy açılamadı: %v", err)
		return
	}
	p.mu.Lock()
	p.listener = l
	p.mu.Unlock()
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", p.target)
			if err != nil {
				_ = client.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, client, server)
			p.mu.Unlock()
			go func() { _, _ = io.Copy(server, client); _ = server.Close() }()
			go func() { _, _ = io.Copy(client, server); _ = client.Close() }()
		}
	}()
}

func (p *proxy) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener = nil
	}
	for _, c := range p.conns {
		_ = c.Close()
	}
	p.conns = nil
}
