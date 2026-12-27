package provider_test

import (
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/mockprovider"
	"smart-campaign-composer/internal/provider"
)

func message(key int) provider.Message {
	return provider.Message{Key: strconv.Itoa(key), Channel: "email", To: "a@example.com", Subject: "Konu", Body: "Metin"}
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	return server.URL
}

func TestEveryStatusHasOneMeaning(t *testing.T) {
	const ok = `{"status":"accepted","id":1}`
	tests := []struct {
		status  int
		body    string
		outcome provider.Outcome
		next    provider.Next
	}{
		{200, ok, provider.Accepted, provider.Done},
		{202, ok, provider.Accepted, provider.Done},
		{200, `{"status":"acc`, provider.Uncertain, provider.Retry},
		{200, `{}`, provider.Uncertain, provider.Retry},
		{204, ``, provider.Uncertain, provider.Retry},
		{301, ``, provider.Rejected, provider.PauseSettings},
		{307, ``, provider.Rejected, provider.PauseSettings},
		{400, ``, provider.Rejected, provider.GiveUp},
		{401, ``, provider.Rejected, provider.PauseSettings},
		{403, ``, provider.Rejected, provider.PauseSettings},
		{404, ``, provider.Rejected, provider.PauseSettings},
		{405, ``, provider.Rejected, provider.PauseSettings},
		{408, ``, provider.Uncertain, provider.Retry},
		{409, ``, provider.Rejected, provider.GiveUp},
		{422, ``, provider.Rejected, provider.GiveUp},
		{429, `{"scope":"message"}`, provider.Rejected, provider.Retry},
		{429, `{"scope":"account"}`, provider.Rejected, provider.PauseAccount},
		{429, `bozuk`, provider.Rejected, provider.Retry},
		{500, ``, provider.Uncertain, provider.Retry},
		{501, ``, provider.Uncertain, provider.Retry},
		{502, ``, provider.Uncertain, provider.Retry},
		{503, ``, provider.Rejected, provider.Retry},
		{504, ``, provider.Uncertain, provider.Retry},
	}
	var followed atomic.Bool
	elsewhere := serve(t, func(http.ResponseWriter, *http.Request) { followed.Store(true) })
	for _, test := range tests {
		t.Run(strconv.Itoa(test.status)+test.body, func(t *testing.T) {
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", elsewhere)
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			})
			got := provider.New(url, provider.Timeout).Send(t.Context(), message(1))
			if got.Outcome != test.outcome || got.Next != test.next || got.Status != test.status {
				t.Errorf("gelen %+v; beklenen %s, %s", got, test.outcome, test.next)
			}
			if (got.Error == "") != (test.outcome == provider.Accepted) {
				t.Errorf("hata metni %q", got.Error)
			}
		})
	}
	if followed.Load() {
		t.Error("yönlendirme izlendi")
	}
}

func TestRetryAfter(t *testing.T) {
	// Provider'ın saati bizimkinden yıllarca geride: fark ancak Date başlığıyla doğru çıkar.
	sent := time.Date(2018, 6, 15, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return sent.Add(d).Format(http.TimeFormat) }
	tests := []struct {
		name, value string
		want        time.Duration
	}{
		{"saniye", "3", 3 * time.Second},
		{"tarih", at(3 * time.Second), 3 * time.Second},
		{"uzun tarih", at(48 * time.Hour), 48 * time.Hour},
		{"yok", "", 0},
		{"sıfır", "0", 0},
		{"negatif", "-5", 0},
		{"artı işaretli", "+5", 0},
		{"kesirli", "1.5", 0},
		{"bozuk", "yarın", 0},
		{"geçmiş tarih", at(-time.Hour), 0},
		{"çok büyük", "9999999999", math.MaxInt64},
		{"sayıya sığmayan", "99999999999999999999999", math.MaxInt64},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Date", at(0))
				if test.value != "" {
					w.Header().Set("Retry-After", test.value)
				}
				w.WriteHeader(http.StatusTooManyRequests)
			})
			got := provider.New(url, provider.Timeout).Send(t.Context(), message(1))
			if got.Wait != test.want || got.RetryAfter != test.value {
				t.Errorf("bekleme %s, başlık %q; beklenen %s", got.Wait, got.RetryAfter, test.want)
			}
		})
	}
}

func TestLostAnswers(t *testing.T) {
	expect := func(t *testing.T, got provider.Result, outcome provider.Outcome, status int) {
		t.Helper()
		if got.Outcome != outcome || got.Next != provider.Retry || got.Status != status || got.Error == "" {
			t.Errorf("gelen %+v; beklenen %s, HTTP %d", got, outcome, status)
		}
	}
	t.Run("bağlantı kurulamadı", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_ = l.Close() // bu adreste artık kimse dinlemiyor
		got := provider.New("http://"+l.Addr().String(), provider.Timeout).Send(t.Context(), message(1))
		expect(t, got, provider.Rejected, 0)
	})
	t.Run("zaman aşımı", func(t *testing.T) {
		url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) // Go sunucusu istemcinin gittiğini ancak bundan sonra fark eder
			<-r.Context().Done()
		})
		got := provider.New(url, 100*time.Millisecond).Send(t.Context(), message(1))
		expect(t, got, provider.Uncertain, 0)
	})
	t.Run("başarılı cevap yarıda kesildi", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{"status":"accepted"}`)) // JSON tam, ama devamı gelecekti
			_ = http.NewResponseController(w).Flush()
			panic(http.ErrAbortHandler)
		})
		got := provider.New(url, provider.Timeout).Send(t.Context(), message(1))
		expect(t, got, provider.Uncertain, 200)
	})
}

// Go'nun gizli tekrarı yalnızca daha önce kullanılmış bir bağlantı koparsa olur.
func TestDroppedReusedConnectionIsNotRetried(t *testing.T) {
	db := dbtest.Pool(t, dbtest.MockSchema(t))
	if err := migrations.Run(t.Context(), db, migrations.MockProvider(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int32
	mock := mockprovider.New(db, func(string, string, int) mockprovider.Answer {
		return mockprovider.Answer{Drop: sent.Add(1) == 2}
	})
	var opened atomic.Int32
	server := httptest.NewUnstartedServer(mock)
	server.Config.ConnState = count(&opened)
	server.Start()
	t.Cleanup(server.Close)
	client := provider.New(server.URL, provider.Timeout)

	if got := client.Send(t.Context(), message(1)); got.Outcome != provider.Accepted {
		t.Fatalf("ilk mesaj: %+v", got)
	}
	if got := client.Send(t.Context(), message(2)); got.Outcome != provider.Uncertain || got.Next != provider.Retry {
		t.Fatalf("kopan mesaj: %+v", got)
	}
	if opened.Load() != 1 {
		t.Fatalf("%d bağlantı açıldı; kopma kullanılmış bağlantıda olmalıydı", opened.Load())
	}
	expectRows(t, db, 2, 2)

	// Aynı anahtarla bilerek tekrar deneyince provider ilk kabulü bildirir.
	if got := client.Send(t.Context(), message(2)); got.Outcome != provider.Accepted {
		t.Fatalf("tekrar: %+v", got)
	}
	expectRows(t, db, 3, 2)
}

func expectRows(t *testing.T, db *pgxpool.Pool, requests, accepted int) {
	t.Helper()
	var r, a int
	if err := db.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM requests), (SELECT count(*) FROM accepted)").Scan(&r, &a); err != nil {
		t.Fatal(err)
	}
	if r != requests || a != accepted {
		t.Fatalf("mock %d istek, %d kabul gördü; beklenen %d, %d", r, a, requests, accepted)
	}
}

func count(opened *atomic.Int32) func(net.Conn, http.ConnState) {
	return func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
}

func TestConnectionsAreReused(t *testing.T) {
	const parallel = 32
	var opened, waiting atomic.Int32
	var gate atomic.Pointer[chan struct{}]
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// 32 istek de gelene kadar kimseye cevap verme: hepsi aynı anda yolda olsun.
		open := *gate.Load()
		if waiting.Add(1) == parallel {
			close(open)
		}
		<-open
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	server.Config.ConnState = count(&opened)
	server.Start()
	t.Cleanup(server.Close)
	client := provider.New(server.URL, provider.Timeout)
	for range 3 {
		open := make(chan struct{})
		gate.Store(&open)
		waiting.Store(0)
		var wg sync.WaitGroup
		for i := range parallel {
			wg.Go(func() {
				if got := client.Send(t.Context(), message(i)); got.Outcome != provider.Accepted {
					t.Errorf("%+v", got)
				}
			})
		}
		wg.Wait()
	}
	if opened.Load() != parallel {
		t.Errorf("3 turda %d bağlantı açıldı, %d yetmeliydi", opened.Load(), parallel)
	}
}

// Postgres'e yazılamayan karakterler sonucun kaybolmasına yol açardı.
func TestErrorTextIsSafeToStore(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "\xff")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"a\u0000b` + strings.Repeat("ş", 300) + `"}`))
	})
	got := provider.New(url, provider.Timeout).Send(t.Context(), message(1))
	if !utf8.ValidString(got.RetryAfter) || !utf8.ValidString(got.Error) || strings.Contains(got.Error, "\x00") {
		t.Errorf("yazılamayan metin: %q, %q", got.RetryAfter, got.Error)
	}
	if n := utf8.RuneCountInString(got.Error); n > 201 {
		t.Errorf("hata metni %d karakter", n)
	}
}
