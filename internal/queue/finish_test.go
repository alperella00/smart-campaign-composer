package queue_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/provider"
	"smart-campaign-composer/internal/queue"
)

var (
	ok200         = provider.Result{Outcome: provider.Accepted, Next: provider.Done, Status: 200}
	error500      = provider.Result{Outcome: provider.Uncertain, Next: provider.Retry, Status: 500, Error: "hata"}
	error400      = provider.Result{Outcome: provider.Rejected, Next: provider.GiveUp, Status: 400, Error: "ret"}
	unauthorized  = provider.Result{Outcome: provider.Rejected, Next: provider.PauseSettings, Status: 401, Error: "key yanlış"}
	disconnected  = provider.Result{Outcome: provider.Uncertain, Next: provider.Retry, Error: "cevap gelmedi"}
	shortestRetry = backoff.Message.Base
)

func limited(next provider.Next, wait time.Duration) provider.Result {
	r := provider.Result{Outcome: provider.Rejected, Next: next, Status: 429, Error: "çok hızlı", Wait: wait}
	if wait > 0 {
		r.RetryAfter = fmt.Sprint(int(wait / time.Second))
	}
	return r
}

func finish(t *testing.T, db *pgxpool.Pool, m queue.Message, r provider.Result) {
	t.Helper()
	if err := queue.Finish(t.Context(), db, m, r, backoff.Message); err != nil {
		t.Fatal(err)
	}
}

// try, mesajın zamanını getirip bir kez alır, gönderir ve sonucu yazar.
func try(t *testing.T, db *pgxpool.Pool, channel string, r provider.Result) queue.Message {
	t.Helper()
	exec(t, db, "UPDATE messages SET claimable_at = now() WHERE status = 'retry_wait'")
	exec(t, db, "UPDATE channels SET paused_until = NULL, pause_reason = NULL")
	m := claim(t, db, channel)
	if v := start(t, db, m, inTime()); v != queue.Send {
		t.Fatalf("son kontrol: %s", v)
	}
	finish(t, db, m, r)
	return m
}

func expectMessage(t *testing.T, db *pgxpool.Pool, id int64, want string) {
	t.Helper()
	got := scan[string](t, db, "SELECT status || ' ' || coalesce(finish_reason, '-') FROM messages WHERE id = $1", id)
	if got != want {
		t.Errorf("mesaj %q, beklenen %q", got, want)
	}
}

// waiting, mesajın sıradaki denemesine kalan süredir.
func waiting(t *testing.T, db *pgxpool.Pool, id int64) time.Duration {
	t.Helper()
	return scan[time.Duration](t, db, "SELECT claimable_at - now() FROM messages WHERE id = $1", id)
}

// between, geçen birkaç milisaniyeye pay bırakır.
func between(t *testing.T, what string, got, low, high time.Duration) {
	t.Helper()
	if got < low-200*time.Millisecond || got > high {
		t.Errorf("%s %s, %s ile %s arasında olmalıydı", what, got, low, high)
	}
}

func TestEveryAttemptStaysVisible(t *testing.T) {
	tests := []struct {
		name    string
		results []provider.Result
		want    string
		rows    []string
	}{
		{"429, 500, 400", []provider.Result{limited(provider.Retry, 2*time.Second), error500, error400}, "unknown rejected",
			[]string{"1 rejected 429 çok hızlı 2", "2 uncertain 500 hata -", "3 rejected 400 ret -"}},
		{"429, 400", []provider.Result{limited(provider.Retry, 2*time.Second), error400}, "failed rejected",
			[]string{"1 rejected 429 çok hızlı 2", "2 rejected 400 ret -"}},
		{"kopma, 200", []provider.Result{disconnected, ok200}, "sent accepted",
			[]string{"1 uncertain 0 cevap gelmedi -", "2 accepted 200 - -"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db, _ := setup(t, 1)
			var m queue.Message
			for i, r := range test.results {
				if i > 0 {
					expectMessage(t, db, m.ID, "retry_wait -")
				}
				m = try(t, db, "sms", r)
			}
			expectMessage(t, db, m.ID, test.want)
			rows, err := db.Query(t.Context(), `SELECT claim_no || ' ' || outcome || ' ' || coalesce(http_status, 0) || ' ' ||
				coalesce(error, '-') || ' ' || coalesce(retry_after, '-') FROM message_attempts ORDER BY claim_no`)
			if err != nil {
				t.Fatal(err)
			}
			got, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(test.rows) {
				t.Errorf("denemeler %q\nbeklenen %q", got, test.rows)
			}
		})
	}
}

func TestEndWithoutRequest(t *testing.T) {
	histories := []struct {
		name, outcome string // outcome boşsa deneme yok, "null" ise sonucu yazılmamış
		uncertain     bool
	}{
		{"deneme yok", "", false},
		{"yalnızca 429", "'rejected'", false},
		{"500", "'uncertain'", true},
		{"sonucu boş", "NULL", true},
	}
	for _, h := range histories {
		for _, reason := range []queue.Reason{queue.Expired, queue.ConsentWithdrawn} {
			t.Run(h.name+" "+string(reason), func(t *testing.T) {
				db, _ := setup(t, 1)
				if h.outcome != "" {
					first := claim(t, db, "sms")
					exec(t, db, `INSERT INTO message_attempts (message_id, claim_no, worker, outcome, finished_at)
						SELECT $1, 1, 'worker-1', o, CASE WHEN o IS NOT NULL THEN now() END FROM (SELECT `+h.outcome+`::text) v (o)`, first.ID)
					exec(t, db, "UPDATE messages SET claimable_at = now() WHERE id = $1", first.ID)
				}
				var m queue.Message
				if reason == queue.Expired {
					// Süre alışta dolmuş olabilir ya da sıra beklerken dolar; ikisi de yakalanmalı.
					exec(t, db, `UPDATE messages SET status = 'retry_wait', claimable_at = now(),
						first_claimed_at = now() - interval '14 minutes 59 seconds' WHERE channel = 'sms'`)
					m = claim(t, db, "sms")
					if m.Expired {
						t.Fatal("süre 1 saniye erken doldu")
					}
					exec(t, db, "UPDATE messages SET first_claimed_at = first_claimed_at - interval '1 second' WHERE id = $1", m.ID)
					if v := start(t, db, m, inTime()); v != queue.TooOld {
						t.Fatalf("son kontrol %s", v)
					}
					exec(t, db, "UPDATE messages SET claimable_at = now() WHERE id = $1", m.ID)
					if m = claim(t, db, "sms"); !m.Expired {
						t.Fatal("alışta süre kontrol edilmedi")
					}
				} else {
					m = claim(t, db, "sms")
					exec(t, db, "UPDATE users SET sms_consent = false")
					if v := start(t, db, m, inTime()); v != queue.NoConsent {
						t.Fatalf("son kontrol %s", v)
					}
				}
				before := attempts(t, db)
				if err := queue.End(t.Context(), db, m, reason); err != nil {
					t.Fatal(err)
				}
				want := map[queue.Reason]string{queue.Expired: "failed", queue.ConsentWithdrawn: "skipped"}[reason]
				if h.uncertain {
					want = "unknown"
				}
				expectMessage(t, db, m.ID, want+" "+string(reason))
				if after := attempts(t, db); after != before {
					t.Errorf("deneme satırı %d'den %d'ye çıktı", before, after)
				}
			})
		}
	}
}

func TestRetryTiming(t *testing.T) {
	db, _ := setup(t, 1)
	// Retry-After yokken 1, 2, 4 saniye; üstüne en fazla yarısı kadar pay.
	for _, step := range []time.Duration{shortestRetry, 2 * shortestRetry, 4 * shortestRetry} {
		m := try(t, db, "sms", error500)
		between(t, "kendi aralığımız", waiting(t, db, m.ID), step, step+step/2)
	}
	// Dördüncü denemede kendi aralığımız 8-12 saniye: kısa Retry-After onu, o da uzununu kısaltmaz.
	m := try(t, db, "sms", limited(provider.Retry, time.Second))
	between(t, "kısa Retry-After", waiting(t, db, m.ID), 8*time.Second, 12*time.Second)
	m = try(t, db, "sms", limited(provider.Retry, 2*time.Minute))
	between(t, "uzun Retry-After", waiting(t, db, m.ID), 2*time.Minute, 2*time.Minute)

	// Sıradaki deneme 15 dakikanın dışına düşüyorsa beklenmez.
	m = try(t, db, "sms", limited(provider.Retry, 15*time.Minute))
	expectMessage(t, db, m.ID, "unknown expired") // daha önce 500 almıştı
}

func TestChannelPause(t *testing.T) {
	db, _ := setup(t, 5)
	left := func(channel string) time.Duration {
		return scan[time.Duration](t, db, "SELECT coalesce(paused_until - now(), '0') FROM channels WHERE name = $1", channel)
	}
	why := func() string { return scan[string](t, db, "SELECT pause_reason FROM channels WHERE name = 'sms'") }

	m := try(t, db, "sms", limited(provider.PauseAccount, 0))
	between(t, "Retry-After'sız account", left("sms"), time.Second, 1500*time.Millisecond)

	try(t, db, "sms", limited(provider.PauseAccount, 5*time.Second))
	between(t, "account", left("sms"), 5*time.Second, 5*time.Second)
	expectNone(t, db, "sms", "duran kanal")

	m = try(t, db, "sms", unauthorized)
	between(t, "ayar hatası", left("sms"), time.Minute, time.Minute)
	expectMessage(t, db, m.ID, "retry_wait -")
	between(t, "ayar hatası alan mesaj", waiting(t, db, m.ID), time.Minute, time.Minute)
	if why() != "key yanlış" {
		t.Errorf("neden %q", why())
	}
	if left("email") != 0 {
		t.Error("email de durdu")
	}

	try(t, db, "email", ok200)
	exec(t, db, "UPDATE channels SET paused_until = now() + interval '1 minute', pause_reason = 'key yanlış' WHERE name = 'sms'")
	exec(t, db, "UPDATE messages SET claimable_at = now() WHERE id = $1", m.ID)
	// Yoldaki başka bir istek kısa duraklama getirdi: uzun olan ve nedeni kalır.
	exec(t, db, "UPDATE messages SET status = 'sending', first_claimed_at = now(), claim_no = 9 WHERE id = 5")
	late := queue.Message{ID: 5, ClaimNo: 9, Channel: "sms"}
	exec(t, db, "INSERT INTO message_attempts (message_id, claim_no, worker) VALUES (5, 9, 'worker-1')")
	finish(t, db, late, limited(provider.PauseAccount, 2*time.Second))
	between(t, "kısa duraklamadan sonra", left("sms"), time.Minute, time.Minute)
	if why() != "key yanlış" {
		t.Errorf("kısa duraklama nedeni değiştirdi: %q", why())
	}
}

func TestLateAnswerOnlyTouchesItsOwnAttempt(t *testing.T) {
	db, _ := setup(t, 1)
	old := claim(t, db, "sms")
	start(t, db, old, inTime())
	exec(t, db, "UPDATE messages SET claimable_at = now() WHERE id = $1", old.ID) // sahiplik doldu
	current := claim(t, db, "sms")                                                // aynı worker ikinci kez aldı
	start(t, db, current, inTime())

	row := "SELECT m::text FROM messages m WHERE id = 1"
	before := scan[string](t, db, row)
	finish(t, db, old, limited(provider.PauseAccount, 7*time.Second))
	if after := scan[string](t, db, row); after != before {
		t.Errorf("geç cevap mesajı değiştirdi:\n%s\n%s", before, after)
	}
	if got := scan[string](t, db, "SELECT string_agg(claim_no || ':' || coalesce(http_status, 0), ' ' ORDER BY claim_no) FROM message_attempts"); got != "1:429 2:0" {
		t.Errorf("denemeler %s", got)
	}
	between(t, "geç gelen account 429'u", scan[time.Duration](t, db, "SELECT paused_until - now() FROM channels WHERE name = 'sms'"),
		7*time.Second, 7*time.Second)
	if err := queue.End(t.Context(), db, old, queue.Expired); err != nil {
		t.Fatal(err)
	}
	expectMessage(t, db, old.ID, "sending -")

	finish(t, db, current, ok200)
	expectMessage(t, db, old.ID, "sent accepted")
	// Bağlantı kopunca sonuç ikinci kez yazılmak istenebilir; ilk yazılan kalır.
	finish(t, db, current, error400)
	expectMessage(t, db, old.ID, "sent accepted")
	if got := scan[int](t, db, "SELECT http_status FROM message_attempts WHERE claim_no = 2"); got != 200 {
		t.Errorf("deneme satırı %d oldu", got)
	}
}

func TestCampaignCompletesWithItsLastMessage(t *testing.T) {
	const campaigns = 50
	a, b := setup(t, 1) // 1. kampanyanın SMS'i ve email'i var
	exec(t, a, "INSERT INTO campaigns (brief, status, approved_at) SELECT 'test', 'sending', now() FROM generate_series(2, $1::int)", campaigns)
	exec(t, a, `INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body)
		SELECT c.id, u.id, ch, 'alıcı', '', 'metin' FROM campaigns c, users u, unnest(ARRAY['sms', 'email']) ch WHERE c.id > 1`)
	for range campaigns {
		sms, email := claim(t, a, "sms"), claim(t, b, "email")
		start(t, a, sms, inTime())
		start(t, b, email, inTime())
		if n := scan[int](t, a, `SELECT count(*) FROM campaigns c WHERE status = 'completed' AND EXISTS
			(SELECT FROM messages WHERE campaign_id = c.id AND status = 'sending')`); n != 0 {
			t.Fatalf("%d kampanya mesajı bitmeden tamamlandı", n)
		}
		var wg sync.WaitGroup
		wg.Go(func() { finish(t, a, sms, ok200) })
		wg.Go(func() { finish(t, b, email, error400) })
		wg.Wait()
	}
	if got := scan[int](t, a, "SELECT count(*) FROM campaigns WHERE status = 'completed' AND completed_at IS NOT NULL"); got != campaigns {
		t.Errorf("%d kampanya tamamlandı, %d bekleniyordu", got, campaigns)
	}
}

func TestWaitingMessageKeepsCampaignOpen(t *testing.T) {
	db, _ := setup(t, 1)
	status := func() string { return scan[string](t, db, "SELECT status FROM campaigns") }
	try(t, db, "email", error500)
	try(t, db, "sms", ok200) // kampanya burada kontrol edilir; email hâlâ tekrar bekliyor
	if status() != "sending" {
		t.Fatalf("tekrar bekleyen mesaj varken kampanya %s oldu", status())
	}
	try(t, db, "email", ok200)
	if status() != "completed" {
		t.Fatalf("son mesajdan sonra kampanya %s", status())
	}
}
