package queue_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/queue"
)

// slowly, aynı şemaya cevapları delay kadar geciken bir bağlantı havuzu açar.
func slowly(t *testing.T, db *pgxpool.Pool, delay func() time.Duration) *pgxpool.Pool {
	t.Helper()
	target := dbtest.URL(t, "TEST_DATABASE_URL")
	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Delay = delay
	proxy.Start(t)
	query := target.Query()
	query.Set("search_path", scan[string](t, db, "SELECT current_schema()"))
	target.Host, target.RawQuery = proxy.Addr, query.Encode()
	return dbtest.Pool(t, target)
}

// expectNotEarly, isteğin son ayrılan andan önce çıkmadığını doğrular; çıksaydı hız sınırı aşılırdı.
func expectNotEarly(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	if early := scan[time.Duration](t, db, `SELECT next_slot_at - interval '1 second' / 95 - clock_timestamp()
		FROM channels WHERE name = 'sms'`); early > 0 {
		t.Errorf("sırasından %s önce gönderildi", early)
	}
}

// Veritabanı 25 ms'den yavaşsa sıra hep geçmiş görünür. Sıra her seferinde aynı şekilde
// alınsaydı mesaj 15 dakika boyunca hiç gönderilemezdi.
func TestSlowDatabaseStillSends(t *testing.T) {
	for _, delay := range []time.Duration{30 * time.Millisecond, 150 * time.Millisecond} {
		t.Run(delay.String(), func(t *testing.T) {
			db, _ := setup(t, 1)
			slow := slowly(t, db, func() time.Duration { return delay })
			m := claim(t, slow, "sms")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			began := time.Now()
			v, err := queue.Begin(ctx, slow, m, "worker-1")
			if err != nil || v != queue.Send {
				t.Fatalf("%s sonra gönderilemedi: sonuç %q, hata %v", time.Since(began).Round(time.Millisecond), v, err)
			}
			expectNotEarly(t, db)
			if got := attempts(t, db); got != 1 {
				t.Errorf("%d deneme satırı açıldı", got)
			}
			t.Logf("%s sonra gönderilebilir", time.Since(began).Round(time.Millisecond))
		})
	}
}

// Takılma geçince sıra ileride kalır; istek yine de o anı beklemeli.
func TestFastAgainAfterAStall(t *testing.T) {
	db, _ := setup(t, 1)
	var stalled atomic.Int32
	slow := slowly(t, db, func() time.Duration {
		if stalled.Add(-1) >= 0 {
			return 60 * time.Millisecond
		}
		return 0
	})
	m := claim(t, slow, "sms")
	stalled.Store(2) // sıra alma sorgusunun iki cevabı
	if v, err := queue.Begin(t.Context(), slow, m, "worker-1"); err != nil || v != queue.Send {
		t.Fatalf("sonuç %q, hata %v", v, err)
	}
	expectNotEarly(t, db)
}

func TestReserveAhead(t *testing.T) {
	db, _ := setup(t, 1)
	slot, err := queue.Reserve(t.Context(), db, "sms", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	between(t, "boş kanalda sıra", slot.Wait, 200*time.Millisecond, 200*time.Millisecond)
	// Kuyruk zaten daha ilerideyse pay eklenmez: sıra boşuna atlanmasın.
	exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '1 minute'")
	next := scan[time.Time](t, db, "SELECT next_slot_at FROM channels WHERE name = 'sms'")
	if slot, err = queue.Reserve(t.Context(), db, "sms", 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !slot.At.Equal(next) {
		t.Errorf("sıra %s, sıradaki boş an %s", slot.At, next)
	}
}

// Kapanış sinyali sırada beklerken gelirse mesaj hiç denenmemiş kalır.
func TestBeginStopsWhileWaiting(t *testing.T) {
	db, _ := setup(t, 1)
	exec(t, db, "UPDATE channels SET next_slot_at = now() + interval '1 minute'")
	m := claim(t, db, "sms")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if v, err := queue.Begin(ctx, db, m, "worker-1"); !errors.Is(err, context.DeadlineExceeded) || v == queue.Send {
		t.Fatalf("sonuç %q, hata %v", v, err)
	}
	if got := attempts(t, db); got != 0 {
		t.Errorf("%d deneme satırı açıldı", got)
	}
}

// afterCheck, son kontrol deneme satırını açınca çağrılır; cevap dönen süre kadar gecikir.
func afterCheck(db *pgxpool.Pool, delay func() time.Duration) func() time.Duration {
	return func() time.Duration {
		var open bool
		err := db.QueryRow(context.Background(), "SELECT EXISTS (SELECT FROM message_attempts WHERE outcome IS NULL)").Scan(&open)
		if err != nil || !open {
			return 0
		}
		return delay()
	}
}

// Son kontrol geçer ama cevabı takılır. İstek geçmiş sırayla çıkarsa, aynı anda takılanlar
// birlikte çıkar ve hız sınırı aşılır.
func TestLateCheckAnswerDoesNotDelayTheRequest(t *testing.T) {
	var once atomic.Bool
	for name, delay := range map[string]func() time.Duration{
		"bir kez 200 ms": func() time.Duration {
			if once.CompareAndSwap(false, true) {
				return 200 * time.Millisecond
			}
			return 0
		},
		// Sıra ileriden alındıkça cevap yetişir; istek yine tam sırasında çıkmalı.
		"her seferinde 100 ms": func() time.Duration { return 100 * time.Millisecond },
	} {
		t.Run(name, func(t *testing.T) {
			db, _ := setup(t, 1)
			slow := slowly(t, db, afterCheck(db, delay))
			m := claim(t, slow, "sms")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if v, err := queue.Begin(ctx, slow, m, "worker-1"); err != nil || v != queue.Send {
				t.Fatalf("sonuç %q, hata %v", v, err)
			}
			late := scan[time.Duration](t, db, `SELECT clock_timestamp() - (next_slot_at - interval '1 second' / 95)
				FROM channels WHERE name = 'sms'`)
			if late < 0 || late > 25*time.Millisecond {
				t.Errorf("istek sırasından %s sonra çıkacaktı", late)
			}
			if got := attempts(t, db); got != 1 {
				t.Errorf("%d deneme satırı", got)
			}
			t.Logf("sırasından %s sonra", late)
		})
	}
}

// Kapanış sinyali, geç kalan denemenin satırı silinirken gelir. Satır kalsaydı hiç gitmemiş
// mesaj "belirsiz" görünürdü.
func TestShutdownRemovesUnsentAttempt(t *testing.T) {
	db, _ := setup(t, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	slow := slowly(t, db, afterCheck(db, func() time.Duration {
		cancel()
		return 200 * time.Millisecond
	}))
	m := claim(t, slow, "sms")
	if v, err := queue.Begin(ctx, slow, m, "worker-1"); !errors.Is(err, context.Canceled) || v == queue.Send {
		t.Fatalf("sonuç %q, hata %v", v, err)
	}
	if got := attempts(t, db); got != 0 {
		t.Errorf("%d deneme satırı kaldı", got)
	}
	release(t, db, m)
	expectMessage(t, db, m.ID, "queued -")
}
