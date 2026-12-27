package worker_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/mockprovider"
	"smart-campaign-composer/internal/provider"
)

func onlySMS(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	exec(t, db, "DELETE FROM messages WHERE channel = 'email'")
}

// tries, bir mesajın denemelerini "alış numarası sonuç" olarak sıralar.
func tries(t *testing.T, db *pgxpool.Pool, id int) string {
	t.Helper()
	return scan[string](t, db, `SELECT coalesce(string_agg(claim_no || ' ' || coalesce(outcome, 'boş'), ', ' ORDER BY claim_no), 'yok')
		FROM message_attempts WHERE message_id = $1`, id)
}

// Provider 2. mesajı kabul eder ama cevap vermeden bağlantıyı koparır. Bağlantı 1. mesajda
// kullanılmıştır; Go'nun kendiliğinden tekrar yolladığı durum budur.
func TestDroppedAnswerIsRetriedOnce(t *testing.T) {
	db, _ := setup(t, 3)
	onlySMS(t, db)
	_, records := mock(t, nil)
	var opened, openedAtDrop atomic.Int32
	server := httptest.NewUnstartedServer(mockprovider.New(records, func(_, recipient string, attempt int) mockprovider.Answer {
		drop := recipient == "+90 2" && attempt == 0
		if drop {
			openedAtDrop.Store(opened.Load())
		}
		return mockprovider.Answer{Drop: drop}
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)

	run(t, db, provider.New(server.URL, provider.Timeout), "worker-1", 1)
	eventually(t, db, 5*time.Second, everythingFinished)
	if n := openedAtDrop.Load(); n != 1 {
		t.Fatalf("kopmada %d bağlantı açılmıştı; kopma kullanılmış bağlantıda olmalıydı", n)
	}
	if got := messages(t, db); got != "sms sent accepted 3" {
		t.Errorf("mesajlar: %s", got)
	}
	if got := tries(t, db, 2); got != "1 uncertain, 2 accepted" {
		t.Errorf("kopan mesajın denemeleri: %s", got)
	}
	if got := scan[string](t, records, "SELECT (SELECT count(*) FROM requests) || ' istek, ' || (SELECT count(*) FROM accepted) || ' kabul'"); got != "4 istek, 3 kabul" {
		t.Errorf("provider'da %s", got)
	}
}

// takeover, işi devralanın başka bir worker ve aynı worker olduğu iki durumu dener.
func takeover(t *testing.T, test func(t *testing.T, second string)) {
	for _, second := range []string{"worker-2", "worker-1"} {
		t.Run("devralan "+second, func(t *testing.T) { test(t, second) })
	}
}

const leaseExpires = "UPDATE messages SET claimable_at = now() WHERE status = 'sending'"

// worker-1 göndermeden önce takılır (sırasını beklerken sahipliği dolar).
func TestStuckBeforeSending(t *testing.T) {
	takeover(t, func(t *testing.T, second string) {
		db, target := setup(t, 1)
		onlySMS(t, db)
		exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '700 milliseconds' WHERE name = 'sms'")
		sender, records := mock(t, func(string, string, int) mockprovider.Answer { return mockprovider.Answer{} })
		stopFirst := run(t, db, sender, "worker-1", 1)
		eventually(t, db, 5*time.Second, "(SELECT claim_no = 1 FROM messages)")
		exec(t, db, leaseExpires)
		run(t, dbtest.Pool(t, target), sender, second, 1)
		eventually(t, db, 5*time.Second, everythingFinished)
		stopFirst()
		if got := tries(t, db, 1); got != "2 accepted" {
			t.Errorf("denemeler: %s", got)
		}
		if n := scan[int](t, records, "SELECT count(*) FROM requests"); n != 1 {
			t.Errorf("%d istek", n)
		}
	})
}

// worker-1 gönderir ama sonucu yazamadan takılır. Provider mesajı kabul etmiş, cevap
// kaybolmuştur. Uyanınca yazacağı sonuç ("belirsiz") yenisinden ("kabul") farklıdır.
func TestStuckAfterSending(t *testing.T) {
	takeover(t, func(t *testing.T, second string) {
		db, target := setup(t, 1)
		onlySMS(t, db)
		sender, records := mock(t, func(_, _ string, attempt int) mockprovider.Answer {
			return mockprovider.Answer{Drop: attempt == 0}
		})
		answered, wake := make(chan struct{}), make(chan struct{})
		stopFirst := run(t, db, senderFunc(func(ctx context.Context, m provider.Message) provider.Result {
			result := sender.Send(ctx, m)
			close(answered)
			<-wake
			return result
		}), "worker-1", 1)
		<-answered
		exec(t, db, leaseExpires)
		run(t, dbtest.Pool(t, target), sender, second, 1)
		eventually(t, db, 5*time.Second, everythingFinished)
		row := "SELECT m::text FROM messages m"
		before := scan[string](t, db, row)
		if got := tries(t, db, 1); got != "1 boş, 2 accepted" {
			t.Errorf("uyanmadan önce denemeler: %s", got)
		}
		close(wake)
		stopFirst()
		if after := scan[string](t, db, row); after != before {
			t.Errorf("geç cevap mesajı değiştirdi:\n%s\n%s", before, after)
		}
		if got := tries(t, db, 1); got != "1 uncertain, 2 accepted" {
			t.Errorf("uyandıktan sonra denemeler: %s", got)
		}
		if got := scan[string](t, records, "SELECT (SELECT count(*) FROM requests) || ' istek, ' || (SELECT count(*) FROM accepted) || ' kabul'"); got != "2 istek, 1 kabul" {
			t.Errorf("provider'da %s", got)
		}
	})
}

// arrivals, gelen istekleri kaydeden sahte provider'dır.
type arrivals struct {
	mu   sync.Mutex
	list []arrival
}

type arrival struct {
	channel, key string
	at           time.Time
}

func (a *arrivals) add(r *http.Request) arrival {
	a.mu.Lock()
	defer a.mu.Unlock()
	body := make([]byte, 512)
	n, _ := r.Body.Read(body)
	channel := "email"
	if strings.Contains(string(body[:n]), `"sms"`) {
		channel = "sms"
	}
	got := arrival{channel, r.Header.Get("Idempotency-Key"), time.Now()}
	a.list = append(a.list, got)
	return got
}

func (a *arrivals) of(match func(arrival) bool) (times []time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, got := range a.list {
		if match(got) {
			times = append(times, got.at)
		}
	}
	return times
}

func accept(w http.ResponseWriter) { _, _ = fmt.Fprint(w, `{"status":"accepted","id":1}`) }

// İlk SMS 429 alır. Kendi aralığımız burada en fazla 150 ms'dir; beklemeyi belirleyen
// Retry-After olmalı.
func TestRetryAfterIsRespected(t *testing.T) {
	for _, scope := range []string{"message", "account"} {
		for _, format := range []string{"saniye", "tarih"} {
			t.Run(scope+" "+format, func(t *testing.T) {
				t.Parallel()
				db, _ := setup(t, 2)
				var seen arrivals
				var until atomic.Pointer[time.Time]
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					got := seen.add(r)
					if got.key != "1" || until.Load() != nil {
						accept(w)
						return
					}
					allowed, header := got.at.Add(time.Second), "1"
					if format == "tarih" {
						allowed = got.at.Add(2 * time.Second).Truncate(time.Second)
						header = allowed.UTC().Format(http.TimeFormat)
					}
					until.Store(&allowed)
					w.Header().Set("Retry-After", header)
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = fmt.Fprintf(w, `{"error":"çok hızlı","scope":%q}`, scope)
				}))
				t.Cleanup(server.Close)
				run(t, db, provider.New(server.URL, provider.Timeout), "worker-1", 1)
				eventually(t, db, 8*time.Second, everythingFinished)

				allowed := *until.Load()
				first := seen.of(func(a arrival) bool { return a.key == "1" })
				if len(first) != 2 {
					t.Fatalf("429 alan mesaj %d kez gönderildi", len(first))
				}
				if early := allowed.Sub(first[1]); early > 0 {
					t.Errorf("tekrar %s erken gitti", early)
				}
				if late := first[1].Sub(allowed); late > 1500*time.Millisecond {
					t.Errorf("tekrar %s geç gitti", late)
				}
				other := seen.of(func(a arrival) bool { return a.key == "2" })[0]
				if waited := !other.Before(allowed); waited != (scope == "account") {
					t.Errorf("öbür SMS bekledi: %v", waited)
				}
				for _, at := range seen.of(func(a arrival) bool { return a.channel == "email" }) {
					if !at.Before(allowed) {
						t.Error("email de bekledi")
					}
				}
			})
		}
	}
}

// Adres veya key yanlışken mesajlar düşmez: yalnızca o kanal 60 saniye durur, süre dolunca
// kendiliğinden devam eder.
func TestWrongSettingsPauseOnlyThatChannel(t *testing.T) {
	for _, status := range []int{401, 403, 404, 405, 302} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			db, _ := setup(t, 2)
			var seen arrivals
			var fixed atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if seen.add(r).channel == "email" || fixed.Load() {
					accept(w)
					return
				}
				w.Header().Set("Location", "/baska-adres")
				w.WriteHeader(status)
			}))
			t.Cleanup(server.Close)
			run(t, db, provider.New(server.URL, provider.Timeout), "worker-1", 1)
			eventually(t, db, 5*time.Second, "(SELECT count(*) = 2 FROM messages WHERE channel = 'email' AND status = 'sent')")
			eventually(t, db, 5*time.Second, "(SELECT paused_until IS NOT NULL FROM channels WHERE name = 'sms')")
			time.Sleep(300 * time.Millisecond) // duran kanala istek gidecekse bu sürede giderdi

			sms := func() int { return len(seen.of(func(a arrival) bool { return a.channel == "sms" })) }
			if n := sms(); n != 1 {
				t.Errorf("duran kanala %d istek gitti", n)
			}
			left := scan[time.Duration](t, db, "SELECT paused_until - now() FROM channels WHERE name = 'sms'")
			if left < 55*time.Second || left > time.Minute {
				t.Errorf("kanal %s daha duracak", left)
			}
			if got, want := scan[string](t, db, "SELECT pause_reason FROM channels WHERE name = 'sms'"), http.StatusText(status); got != want {
				t.Errorf("neden %q, beklenen %q", got, want)
			}

			// 60 saniyeyi beklemeden geçmiş gibi yapıyoruz; duraklamayı biz kaldırmıyoruz.
			fixed.Store(true)
			exec(t, db, "UPDATE messages SET claimable_at = claimable_at - interval '1 minute' WHERE status = 'retry_wait'")
			exec(t, db, "UPDATE channels SET paused_until = paused_until - interval '1 minute' WHERE name = 'sms'")
			eventually(t, db, 5*time.Second, everythingFinished)
			if got := messages(t, db); got != "sms sent accepted 2, email sent accepted 2" {
				t.Errorf("mesajlar: %s", got)
			}
			if n := sms(); n != 3 {
				t.Errorf("toplam %d SMS isteği", n)
			}
		})
	}
}
