package worker_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/mockprovider"
	"smart-campaign-composer/internal/provider"
	"smart-campaign-composer/internal/worker"
)

var fast = backoff.Policy{Base: 20 * time.Millisecond, Max: 100 * time.Millisecond}

// setup, people kişiye birer SMS ve email yazılmış, onaylanmış bir kampanya kurar.
func setup(t *testing.T, people int) (*pgxpool.Pool, *url.URL) {
	t.Helper()
	target := dbtest.Schema(t)
	db := dbtest.Pool(t, target)
	if err := migrations.Run(t.Context(), db, migrations.Composer(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO cities VALUES ('İzmir')`)
	exec(t, db, `INSERT INTO users (email, phone, city, sms_consent, email_consent)
		SELECT n || '@example.com', '+90 ' || n, 'İzmir', true, true FROM generate_series(1, $1::int) n`, people)
	exec(t, db, `INSERT INTO campaigns (brief, status, approved_at) VALUES ('test', 'sending', now())`)
	exec(t, db, `INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body)
		SELECT 1, u.id, 'sms', u.phone, '', 'sms ' || u.id FROM users u UNION ALL
		SELECT 1, u.id, 'email', u.email, 'konu ' || u.id, 'email ' || u.id FROM users u`)
	return db, target
}

// mock, gerçek mock provider'ı kendi veritabanıyla açar.
func mock(t *testing.T, plan mockprovider.Plan) (sender *provider.Client, records *pgxpool.Pool) {
	t.Helper()
	records = dbtest.Pool(t, dbtest.MockSchema(t))
	if err := migrations.Run(t.Context(), records, migrations.MockProvider(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(mockprovider.New(records, plan))
	t.Cleanup(server.Close)
	return provider.New(server.URL, provider.Timeout), records
}

// run worker'ı başlatır. Dönen fonksiyon kapanış sinyali yollar ve eldeki işin bitmesini bekler.
func run(t *testing.T, db *pgxpool.Pool, sender worker.Sender, name string, perChannel int) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := worker.Worker{DB: db, Sender: sender, Name: name, PerChannel: perChannel,
		Idle: 20 * time.Millisecond, Retry: fast, Outage: fast}
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("worker 10 saniyede kapanmadı")
		}
	}
	t.Cleanup(stop)
	return stop
}

// senderFunc, provider yerine geçen fonksiyondur.
type senderFunc func(ctx context.Context, m provider.Message) provider.Result

func (f senderFunc) Send(ctx context.Context, m provider.Message) provider.Result { return f(ctx, m) }

var ok200 = provider.Result{Outcome: provider.Accepted, Next: provider.Done, Status: 200}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func scan[T any](t *testing.T, db *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := db.QueryRow(t.Context(), sql, args...).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

// eventually, koşul tutana kadar bekler.
func eventually(t *testing.T, db *pgxpool.Pool, limit time.Duration, condition string) {
	t.Helper()
	for deadline := time.Now().Add(limit); !scan[bool](t, db, "SELECT "+condition); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s içinde olmadı: %s\nmesajlar: %s", limit, condition, messages(t, db))
		}
	}
}

func messages(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	return scan[string](t, db, `SELECT string_agg(channel || ' ' || status || ' ' || coalesce(finish_reason, '-') || ' ' || n, ', ' ORDER BY channel DESC, status, finish_reason)
		FROM (SELECT channel, status, finish_reason, count(*) n FROM messages GROUP BY 1, 2, 3) g`)
}

const everythingFinished = `NOT EXISTS (SELECT FROM messages WHERE status IN ('queued', 'retry_wait', 'sending'))`

// Uygulamadaki hatalarla (429, 500, yavaş cevap, kopma, kalıcı ret) iki worker birlikte çalışır.
func TestTwoWorkersSendEachMessageOnce(t *testing.T) {
	const people = 300
	db, target := setup(t, people)
	sender, records := mock(t, mockprovider.FixedFaults)
	run(t, db, sender, "worker-1", 16)
	run(t, dbtest.Pool(t, target), sender, "worker-2", 16)
	eventually(t, db, 30*time.Second, everythingFinished)

	if got := scan[string](t, db, "SELECT status FROM campaigns"); got != "completed" {
		t.Errorf("kampanya %s", got)
	}
	if n := scan[int](t, db, "SELECT count(DISTINCT worker) FROM message_attempts"); n != 2 {
		t.Errorf("%d worker çalıştı", n)
	}
	// Hiçbir gizli istek yok: provider'a gelen her isteğin bir deneme satırı var.
	attempts := scan[int](t, db, "SELECT count(*) FROM message_attempts")
	if requests := scan[int](t, records, "SELECT count(*) FROM requests"); requests != attempts {
		t.Errorf("%d istek, %d deneme satırı", requests, attempts)
	}
	if n := scan[int](t, records, "SELECT count(*) FROM requests WHERE scope = 'account'"); n != 0 {
		t.Errorf("hız sınırı %d kez aşıldı", n)
	}
	busiest := scan[int](t, records, `SELECT max(n) FROM (SELECT count(*) OVER (PARTITION BY channel ORDER BY arrived_at
		RANGE BETWEEN CURRENT ROW AND '999999 microseconds' FOLLOWING) AS n FROM requests) w`)
	if busiest > 100 {
		t.Errorf("bir saniyede %d istek geldi", busiest)
	}

	// Doğru kişiye doğru metin gitti ve durum provider'ın kaydıyla aynı.
	rows, err := db.Query(t.Context(), "SELECT id, channel, recipient, subject, body, status FROM messages ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var id int64
		var m mockprovider.Message
		var status string
		if err := rows.Scan(&id, &m.Channel, &m.To, &m.Subject, &m.Body, &status); err != nil {
			t.Fatal(err)
		}
		seen++
		content, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(content)
		key := strconv.FormatInt(id, 10)
		if !scan[bool](t, records, "SELECT count(*) > 0 AND bool_and(content_hash = $2) FROM requests WHERE idempotency_key = $1",
			key, hex.EncodeToString(hash[:])) {
			t.Errorf("mesaj %d başka içerikle gitti ya da hiç gitmedi", id)
		}
		want := "sent"
		if mockprovider.FixedFaults(m.Channel, m.To, 1).Status == 400 {
			want = "failed"
		}
		accepted := scan[bool](t, records, "SELECT EXISTS (SELECT FROM accepted WHERE idempotency_key = $1)", key)
		if status != want || accepted != (want == "sent") {
			t.Errorf("mesaj %d %s, beklenen %s; provider kabul etti: %v", id, status, want, accepted)
		}
	}
	if seen != 2*people {
		t.Errorf("%d mesaj kontrol edildi", seen)
	}
	t.Logf("%d istek, en yoğun saniyede %d; %s", attempts, busiest, messages(t, db))
}

// Kapanışta SMS isteği yolda, email hız sınırı sırasını bekliyor.
func TestShutdownFinishesRequestAndReturnsWaitingMessage(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '1 minute' WHERE name = 'email'")
	sent := make(chan struct{})
	stop := run(t, db, senderFunc(func(ctx context.Context, _ provider.Message) provider.Result {
		close(sent)
		if backoff.Sleep(ctx, 500*time.Millisecond) != nil {
			return provider.Result{Outcome: provider.Uncertain, Next: provider.Retry, Error: "istek yarıda kesildi"}
		}
		return ok200
	}), "worker-1", 2)
	<-sent
	eventually(t, db, 5*time.Second, "(SELECT status = 'sending' FROM messages WHERE channel = 'email')")
	began := time.Now()
	stop()
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("kapanış %s sürdü", took)
	}
	if got := messages(t, db); got != "sms sent accepted 1, email queued - 1" {
		t.Errorf("mesajlar: %s", got)
	}
	if !scan[bool](t, db, "SELECT claimable_at = created_at AND first_claimed_at IS NULL FROM messages WHERE channel = 'email'") {
		t.Error("email kuyruktaki eski yerine dönmedi")
	}
	if n := scan[int](t, db, "SELECT count(*) FROM message_attempts"); n != 1 {
		t.Errorf("%d deneme satırı", n)
	}
}

// Mesaj sırasını beklerken kişi SMS iznini çeker; email'i yine gider.
func TestConsentWithdrawnWhileWaiting(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '500 milliseconds' WHERE name = 'sms'")
	sender, records := mock(t, func(string, string, int) mockprovider.Answer { return mockprovider.Answer{} })
	run(t, db, sender, "worker-1", 2)
	eventually(t, db, 5*time.Second, "(SELECT status = 'sending' FROM messages WHERE channel = 'sms')")
	exec(t, db, "UPDATE users SET sms_consent = false")
	eventually(t, db, 5*time.Second, everythingFinished)
	if got := messages(t, db); got != "sms skipped consent_withdrawn 1, email sent accepted 1" {
		t.Errorf("mesajlar: %s", got)
	}
	if got := scan[string](t, records, "SELECT string_agg(channel, ',') FROM requests"); got != "email" {
		t.Errorf("istekler: %s", got)
	}
	if n := scan[int](t, db, "SELECT count(*) FROM message_attempts"); n != 1 {
		t.Errorf("%d deneme satırı", n)
	}
}

// Mesaj sırasını beklerken kanal durur; süre dolunca kendiliğinden gider.
func TestPausedWhileWaiting(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '300 milliseconds' WHERE name = 'sms'")
	run(t, db, senderFunc(func(context.Context, provider.Message) provider.Result { return ok200 }), "worker-1", 2)
	eventually(t, db, 5*time.Second, "(SELECT status = 'sending' FROM messages WHERE channel = 'sms')")
	exec(t, db, "UPDATE channels SET paused_until = now() + interval '1 second', pause_reason = 'test' WHERE name = 'sms'")
	eventually(t, db, 900*time.Millisecond, "(SELECT status = 'queued' FROM messages WHERE channel = 'sms')")
	eventually(t, db, 5*time.Second, everythingFinished)
	if !scan[bool](t, db, `SELECT a.started_at >= c.paused_until FROM message_attempts a JOIN messages m ON m.id = a.message_id
		JOIN channels c ON c.name = m.channel WHERE m.channel = 'sms'`) {
		t.Error("kanal dururken istek atıldı")
	}
}

func TestExpiredMessageIsNotSent(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE messages SET status = 'retry_wait', first_claimed_at = now() - interval '16 minutes'")
	exec(t, db, "UPDATE channels SET next_slot_at = '2020-01-01'")
	run(t, db, senderFunc(func(_ context.Context, m provider.Message) provider.Result {
		t.Errorf("mesaj %s gönderildi", m.Key)
		return ok200
	}), "worker-1", 2)
	eventually(t, db, 5*time.Second, everythingFinished)
	if got := messages(t, db); got != "sms failed expired 1, email failed expired 1" {
		t.Errorf("mesajlar: %s", got)
	}
	if !scan[bool](t, db, "SELECT bool_and(next_slot_at = '2020-01-01') FROM channels") {
		t.Error("gönderilmeyecek mesaj hız sınırından sıra aldı")
	}
}

// Tek mesajdaki beklenmedik hata öbürlerini durdurmaz.
func TestPanicOnlyAffectsItsMessage(t *testing.T) {
	db, _ := setup(t, 3)
	run(t, db, senderFunc(func(_ context.Context, m provider.Message) provider.Result {
		if m.Key == "1" {
			panic("bozuk mesaj")
		}
		return ok200
	}), "worker-1", 1)
	eventually(t, db, 5*time.Second, "(SELECT count(*) = 5 FROM messages WHERE status = 'sent')")
	if got := messages(t, db); got != "sms sending - 1, sms sent accepted 2, email sent accepted 3" {
		t.Errorf("mesajlar: %s", got)
	}
}

// İstek yoldayken veritabanı kopar. Sonuç kaybolmaz, mesaj ikinci kez gönderilmez, worker
// kalan mesajlara devam eder.
func TestResultSurvivesDatabaseOutage(t *testing.T) {
	db, target := setup(t, 3)
	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Start(t)
	target.Host = proxy.Addr
	var once sync.Once
	var calls atomic.Int32
	stop := run(t, dbtest.Pool(t, target), senderFunc(func(context.Context, provider.Message) provider.Result {
		calls.Add(1)
		once.Do(func() {
			proxy.Stop()
			time.AfterFunc(400*time.Millisecond, func() { proxy.Start(t) })
		})
		return ok200
	}), "worker-1", 1)
	// Başka goroutine o sırada mesaj almış olabilir; onun sahipliği 30 saniye sonra dolar.
	eventually(t, db, 10*time.Second, "(SELECT count(*) >= 5 FROM messages WHERE status = 'sent')")
	stop() // yoldaki isteğin sonucu da yazılsın, sayılar ondan sonra karşılaştırılır
	if !scan[bool](t, db, "SELECT count(*) = 0 FROM message_attempts WHERE claim_no > 1 AND outcome = 'accepted'") {
		t.Error("gönderilmiş mesaj yeniden gönderildi")
	}
	if n := scan[int](t, db, "SELECT count(*) FROM messages WHERE status = 'sent'"); int(calls.Load()) != n {
		t.Errorf("%d istek atıldı, %d mesaj gönderildi", calls.Load(), n)
	}
}
