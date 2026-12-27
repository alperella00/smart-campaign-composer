// Package dbtest, gerçek Postgres kullanan testlerin ortak yardımcılarını tutar.
package dbtest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// URL, make test'in verdiği veritabanı adresini okur.
func URL(t *testing.T, key string) *url.URL {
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

// Schema, teste boş bir şema (aynı veritabanında ayrı bir bölme) açar ve bağlantıları
// oraya yönlendiren adresi döner. Test bitince şema silinir.
func Schema(t *testing.T) *url.URL {
	t.Helper()
	return schemaIn(t, "TEST_DATABASE_URL")
}

// MockSchema aynısını mock provider'ın veritabanında yapar.
func MockSchema(t *testing.T) *url.URL {
	t.Helper()
	return schemaIn(t, "TEST_MOCK_DATABASE_URL")
}

func schemaIn(t *testing.T, key string) *url.URL {
	t.Helper()
	target := URL(t, key)
	admin := Pool(t, target)
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Errorf("şema silinemedi: %v", err)
		}
	})
	query := target.Query()
	query.Set("search_path", name)
	target.RawQuery = query.Encode()
	return target
}

// Pool, test bitince kapanan bir bağlantı havuzu açar.
func Pool(t *testing.T, target *url.URL) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), target.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Proxy, Postgres'in önünde durur; kapatıp açarak kesintiyi, Delay ile yavaş veritabanını
// taklit ederiz.
type Proxy struct {
	Delay        func() time.Duration // her cevap bu kadar geç ulaşır; Start'tan önce verilir
	Addr, target string
	mu           sync.Mutex
	listener     net.Listener
	conns        []net.Conn
}

func NewProxy(t *testing.T, target string) *Proxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close() // adresi ayırdık; Start çağrılana kadar kapalı
	p := &Proxy{Addr: addr, target: target}
	t.Cleanup(p.Stop)
	return p
}

func (p *Proxy) Start(t *testing.T) {
	l, err := net.Listen("tcp", p.Addr)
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
			go func() { _, _ = io.Copy(delayed{client, p.Delay}, server); _ = client.Close() }()
		}
	}()
}

type delayed struct {
	io.Writer
	delay func() time.Duration
}

func (d delayed) Write(b []byte) (int, error) {
	if d.delay != nil {
		time.Sleep(d.delay())
	}
	return d.Writer.Write(b)
}

func (p *Proxy) Stop() {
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
