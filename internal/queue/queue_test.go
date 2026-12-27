package queue_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/queue"
)

// setup, people kişiye birer SMS ve birer email yazılmış bir kuyruk kurar. İki havuz
// döner: iki ayrı worker process'i gibi davranırlar.
func setup(t *testing.T, people int) (a, b *pgxpool.Pool) {
	t.Helper()
	target := dbtest.Schema(t)
	a, b = dbtest.Pool(t, target), dbtest.Pool(t, target)
	if err := migrations.Run(t.Context(), a, migrations.Composer(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	exec(t, a, `INSERT INTO cities VALUES ('İzmir')`)
	exec(t, a, `INSERT INTO users (email, phone, city, sms_consent, email_consent)
		SELECT n || '@example.com', '+90 ' || n, 'İzmir', true, true FROM generate_series(1, $1::int) n`, people)
	exec(t, a, `INSERT INTO campaigns (brief, status, approved_at) VALUES ('test', 'sending', now())`)
	exec(t, a, `INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body)
		SELECT c.id, u.id, 'sms', u.phone, '', 'sms ' || u.id FROM campaigns c, users u ORDER BY u.id`)
	exec(t, a, `INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body)
		SELECT c.id, u.id, 'email', u.email, 'konu ' || u.id, 'email ' || u.id FROM campaigns c, users u ORDER BY u.id`)
	return a, b
}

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

func claim(t *testing.T, db *pgxpool.Pool, channel string) queue.Message {
	t.Helper()
	m, ok, err := queue.Claim(t.Context(), db, channel)
	if err != nil || !ok {
		t.Fatalf("%s alınamadı: ok=%v, hata=%v", channel, ok, err)
	}
	return m
}

func expectNone(t *testing.T, db *pgxpool.Pool, channel, why string) {
	t.Helper()
	m, ok, err := queue.Claim(t.Context(), db, channel)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatalf("%s: mesaj %d alındı", why, m.ID)
	}
}

func TestTwoWorkersClaimEachMessageOnce(t *testing.T) {
	const people = 300
	a, b := setup(t, people)
	var (
		mu   sync.Mutex
		seen = map[int64]int{}
		wg   sync.WaitGroup
	)
	for i := range 32 {
		db, channel := a, "sms"
		if i%2 == 1 {
			db = b
		}
		if i%4 >= 2 {
			channel = "email"
		}
		wg.Go(func() {
			for {
				m, ok, err := queue.Claim(t.Context(), db, channel)
				if err != nil {
					t.Error(err)
					return
				}
				if !ok {
					return
				}
				if m.Channel != channel || m.ClaimNo != 1 {
					t.Errorf("%s istendi, gelen: %+v", channel, m)
					return // yoksa hep aynı mesajı alan hatalı kod testi bitirmez
				}
				mu.Lock()
				seen[m.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	for id, times := range seen {
		if times != 1 {
			t.Errorf("mesaj %d %d kez alındı", id, times)
		}
	}
	if len(seen) != 2*people {
		t.Errorf("%d mesaj alındı, %d bekleniyordu", len(seen), 2*people)
	}
}

func TestClaimReturnsTheStoredMessage(t *testing.T) {
	db, _ := setup(t, 1)
	m := claim(t, db, "email")
	want := queue.Message{ID: m.ID, ClaimNo: 1, Channel: "email", Recipient: "1@example.com", Subject: "konu 1", Body: "email 1"}
	if m != want {
		t.Fatalf("gelen %+v, beklenen %+v", m, want)
	}
	left := scan[time.Duration](t, db, "SELECT claimable_at - now() FROM messages WHERE id = $1", m.ID)
	if left < 25*time.Second || left > 30*time.Second {
		t.Fatalf("kalan sahiplik %s, 30 saniyeye yakın olmalıydı", left)
	}
}

func TestExpiredLeaseIsTakenOver(t *testing.T) {
	a, b := setup(t, 1)
	first := claim(t, a, "sms")
	expectNone(t, b, "sms", "sahipliği süren mesaj")

	// Worker çöktü: 30 saniye geçmiş gibi yapıyoruz.
	exec(t, a, `UPDATE messages SET claimable_at = now() - interval '1 ms',
		first_claimed_at = first_claimed_at - interval '31 s' WHERE id = $1`, first.ID)
	started := scan[time.Time](t, a, "SELECT first_claimed_at FROM messages WHERE id = $1", first.ID)

	second := claim(t, b, "sms")
	if second.ID != first.ID || second.ClaimNo != 2 {
		t.Fatalf("devralınan %+v; aynı mesaj ve alış numarası 2 olmalıydı", second)
	}
	if got := scan[time.Time](t, a, "SELECT first_claimed_at FROM messages WHERE id = $1", first.ID); !got.Equal(started) {
		t.Fatalf("15 dakikanın başlangıcı %s'den %s'ye kaydı", started, got)
	}
	expectNone(t, a, "sms", "devralınan mesaj")
}

func TestOnlyDueMessagesAreClaimed(t *testing.T) {
	db, _ := setup(t, 6)
	// Mesaj 1: tekrar zamanı gelmedi. 2: geldi. 3-6: bitti. SMS'lerin numaraları 1-6'dır.
	exec(t, db, `UPDATE messages SET status = 'retry_wait', first_claimed_at = now(),
		claimable_at = now() + CASE id WHEN 1 THEN interval '1 minute' ELSE interval '-1 ms' END WHERE id IN (1, 2)`)
	exec(t, db, `UPDATE messages SET status = (ARRAY['sent', 'failed', 'unknown', 'skipped'])[id - 2],
		first_claimed_at = now(), finish_reason = 'expired', claimable_at = now() - interval '1 hour' WHERE id IN (3, 4, 5, 6)`)
	if m := claim(t, db, "sms"); m.ID != 2 {
		t.Fatalf("mesaj %d alındı, 2 bekleniyordu", m.ID)
	}
	expectNone(t, db, "sms", "zamanı gelmemiş veya bitmiş mesaj")
}

func TestStartedMessagesComeBeforeNewOnes(t *testing.T) {
	db, _ := setup(t, 4)
	// 3 tekrar deneme bekliyordu, 4'ün worker'ı çöktü; ikisinin de zamanı yeni geldi.
	// 1 ve 2 bir saattir sırada, ama hiç alınmadılar.
	exec(t, db, "UPDATE messages SET claimable_at = now() - interval '1 hour' WHERE id IN (1, 2)")
	exec(t, db, `UPDATE messages SET status = 'retry_wait', first_claimed_at = now(), claimable_at = now() - interval '2 ms' WHERE id = 3`)
	exec(t, db, `UPDATE messages SET status = 'sending', first_claimed_at = now(), claimable_at = now() - interval '1 ms' WHERE id = 4`)
	for _, want := range []int64{3, 4, 1, 2} {
		if m := claim(t, db, "sms"); m.ID != want {
			t.Fatalf("mesaj %d alındı, sıra %d'deydi", m.ID, want)
		}
	}
}

func TestPausedChannelIsNotClaimed(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE channels SET paused_until = now() + interval '1 minute', pause_reason = 'HTTP 401' WHERE name = 'sms'")
	expectNone(t, db, "sms", "duran kanal")
	if got := scan[string](t, db, "SELECT status FROM messages WHERE channel = 'sms'"); got != "queued" {
		t.Fatalf("duran kanalın mesajı %s oldu; süresi işlemeden beklemeliydi", got)
	}
	claim(t, db, "email")

	exec(t, db, "UPDATE channels SET paused_until = now() - interval '1 ms' WHERE name = 'sms'")
	claim(t, db, "sms")
}

func TestClaimDoesNotWaitForLockedMessage(t *testing.T) {
	a, b := setup(t, 2)
	tx, err := a.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var locked int64
	if err := tx.QueryRow(t.Context(), "SELECT id FROM messages WHERE channel = 'sms' ORDER BY id LIMIT 1 FOR UPDATE").Scan(&locked); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	m, ok, err := queue.Claim(ctx, b, "sms")
	if err != nil || !ok || m.ID == locked {
		t.Fatalf("kilitli mesaj %d; gelen %+v, ok=%v, hata=%v", locked, m, ok, err)
	}
}
