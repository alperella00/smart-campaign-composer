package queue_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/queue"
)

// inTime, geç kalması mümkün olmayan bir sıradır; testler yavaş makinede de aynı sonucu verir.
func inTime() queue.Slot { return queue.Slot{At: time.Now().Add(time.Hour)} }

func start(t *testing.T, db *pgxpool.Pool, m queue.Message, slot queue.Slot) queue.Verdict {
	t.Helper()
	v, _, err := queue.Start(t.Context(), db, m, slot, "worker-1")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func release(t *testing.T, db *pgxpool.Pool, m queue.Message) {
	t.Helper()
	if err := queue.Release(t.Context(), db, m); err != nil {
		t.Fatal(err)
	}
}

func attempts(t *testing.T, db *pgxpool.Pool) int {
	t.Helper()
	return scan[int](t, db, "SELECT count(*) FROM message_attempts")
}

func TestSlotsStartAfterTheLockAndNeverOverlap(t *testing.T) {
	a, b := setup(t, 1)
	// Boş geçen bir saat birikmiş hak vermemeli.
	exec(t, a, "UPDATE channels SET next_slot_at = now() - interval '1 hour'")

	tx, err := a.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT FROM channels WHERE name = 'sms' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	slots := make([]queue.Slot, 20)
	var wg sync.WaitGroup
	for i := range slots {
		db := a
		if i%2 == 1 {
			db = b
		}
		wg.Go(func() {
			var err error
			if slots[i], err = queue.Reserve(t.Context(), db, "sms", 0); err != nil {
				t.Error(err)
			}
		})
	}
	email, err := queue.Reserve(t.Context(), b, "email", 0) // diğer kanal bu kilidi beklemez
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	var unlocked time.Time
	if err := tx.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&unlocked); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	if !email.At.Before(unlocked) {
		t.Error("email sırası SMS'in kilidini bekledi")
	}
	slices.SortFunc(slots, func(x, y queue.Slot) int { return x.At.Compare(y.At) })
	if slots[0].At.Before(unlocked) {
		t.Errorf("ilk sıra kilit açılmadan %s önceye düştü", unlocked.Sub(slots[0].At))
	}
	for i := 1; i < len(slots); i++ {
		if gap := slots[i].At.Sub(slots[i-1].At); gap < 10*time.Millisecond { // 100/sn sınırının aralığı
			t.Errorf("%d. ve %d. sıra arasında yalnızca %s var", i, i+1, gap)
		}
	}
	if last := slots[len(slots)-1]; last.Wait <= 0 {
		t.Errorf("son sıranın bekleme süresi %s, pozitif olmalıydı", last.Wait)
	}
}

func TestStartOpensAttemptAndRenewsLease(t *testing.T) {
	a, b := setup(t, 1)
	m := claim(t, a, "sms")
	exec(t, a, "UPDATE messages SET claimable_at = now() + interval '1 second' WHERE id = $1", m.ID)
	if v := start(t, a, m, inTime()); v != queue.Send {
		t.Fatalf("sonuç %s", v)
	}
	left := scan[time.Duration](t, a, "SELECT claimable_at - now() FROM messages WHERE id = $1", m.ID)
	if left < 25*time.Second || left > 30*time.Second {
		t.Fatalf("kalan sahiplik %s, 30 saniyeye yenilenmeliydi", left)
	}
	expectNone(t, b, "sms", "isteği yolda olan mesaj")
	if got := scan[string](t, a, `SELECT message_id || ' ' || claim_no || ' ' || worker || ' ' || (outcome IS NULL)
		FROM message_attempts`); got != "1 1 worker-1 true" {
		t.Fatalf("deneme satırı: %s", got)
	}
	// Aynı alışla ikinci istek atılamaz.
	if v, _, err := queue.Start(t.Context(), a, m, inTime(), "worker-1"); err == nil {
		t.Fatalf("aynı alış ikinci kez başladı: %s", v)
	}
}

func TestStartRefuses(t *testing.T) {
	dbNow := func(t *testing.T, db *pgxpool.Pool) time.Time {
		return scan[time.Time](t, db, "SELECT clock_timestamp()")
	}
	tests := []struct {
		name string
		want queue.Verdict
		sql  string
		late time.Duration
	}{
		{"SMS izni çekildi", queue.NoConsent, "UPDATE users SET sms_consent = false", 0},
		{"kanal durdu", queue.Paused, "UPDATE channels SET paused_until = now() + interval '1 minute', pause_reason = 'HTTP 401' WHERE name = 'sms'", 0},
		{"sıra 26 ms geçti", queue.Late, "", 26 * time.Millisecond},
		{"başka worker aldı", queue.Lost, "UPDATE messages SET claim_no = claim_no + 1", 0},
		{"mesaj bitti", queue.Lost, "UPDATE messages SET status = 'sent', finish_reason = 'accepted'", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db, _ := setup(t, 1)
			sms, email := claim(t, db, "sms"), claim(t, db, "email")
			if test.sql != "" {
				exec(t, db, test.sql)
			}
			slot := inTime()
			if test.late > 0 {
				slot.At = dbNow(t, db).Add(-test.late)
			}
			row := "SELECT m::text FROM messages m WHERE channel = 'sms'"
			before := scan[string](t, db, row)
			if v := start(t, db, sms, slot); v != test.want {
				t.Fatalf("sonuç %s, beklenen %s", v, test.want)
			}
			if after := scan[string](t, db, row); after != before || attempts(t, db) != 0 {
				t.Fatalf("istek atılmayacaktı, ama kayıt değişti:\n%s\n%s", before, after)
			}
			switch test.want {
			case queue.NoConsent, queue.Paused: // email'e dokunmaz
				if v := start(t, db, email, inTime()); v != queue.Send {
					t.Fatalf("email sonucu %s", v)
				}
			case queue.Late: // yeni sırayla aynı alış devam eder
				if v := start(t, db, sms, inTime()); v != queue.Send {
					t.Fatalf("yeni sırayla sonuç %s", v)
				}
			}
		})
	}
}

func TestReleasedUntriedMessageKeepsItsPlace(t *testing.T) {
	db, _ := setup(t, 3)
	exec(t, db, "UPDATE messages SET created_at = now() - interval '1 hour', claimable_at = now() - interval '1 hour'")
	first := claim(t, db, "sms")
	release(t, db, first)
	if got := scan[bool](t, db, "SELECT status = 'queued' AND first_claimed_at IS NULL FROM messages WHERE id = $1", first.ID); !got {
		t.Fatal("hiç denenmemiş mesajın 15 dakikası sıfırlanmadı")
	}
	again := claim(t, db, "sms")
	if again.ID != first.ID || again.ClaimNo != 2 {
		t.Fatalf("sıradaki %+v; bırakılan mesaj %d yerini korumalıydı", again, first.ID)
	}
}

func TestReleasedTriedMessageKeepsItsClock(t *testing.T) {
	db, _ := setup(t, 1)
	m := claim(t, db, "sms")
	start(t, db, m, inTime())
	exec(t, db, `UPDATE messages SET status = 'retry_wait', first_claimed_at = now() - interval '5 minutes', claimable_at = now() WHERE id = $1`, m.ID)
	clock := "SELECT first_claimed_at FROM messages WHERE id = 1"
	started := scan[time.Time](t, db, clock)

	second := claim(t, db, "sms")
	release(t, db, second)
	if got := scan[string](t, db, "SELECT status FROM messages WHERE id = 1"); got != "retry_wait" {
		t.Fatalf("durum %s", got)
	}
	if got := scan[time.Time](t, db, clock); !got.Equal(started) {
		t.Fatalf("15 dakikanın başlangıcı %s'den %s'ye kaydı", started, got)
	}

	// Mesajı yeniden aldık; eski alışın gecikmiş bırakması ona dokunmamalı.
	claim(t, db, "sms")
	release(t, db, second)
	if got := scan[string](t, db, "SELECT status FROM messages WHERE id = 1"); got != "sending" {
		t.Fatalf("eski sahip mesajı bıraktı, durum %s", got)
	}
}
