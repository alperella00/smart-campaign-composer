package queue

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// slotGap, bir kanalda iki gönderim arasındaki süredir: saniyede 95 istek.
	slotGap = time.Second / 95
	// maxLate, sıranın üstünden en fazla ne kadar geçebileceğidir (Karar 6).
	maxLate = 25 * time.Millisecond
)

// Slot, kanalın hız sınırında ayrılmış bir gönderim anıdır.
type Slot struct {
	At   time.Time     // veritabanı saatiyle
	Wait time.Duration // o ana kadar beklenecek süre
}

// Reserve, kanalın sıradaki boş anını ayırır. Bütün worker'lar aynı satırdan yer aldığı
// için toplam hız worker sayısına bağlı değildir. Bekleme burada yapılmaz: çağıran, Wait
// kadar beklerken veritabanı bağlantısını tutmaz.
//
// Sıra en erken ahead kadar sonradır; yavaş veritabanında son kontrole zaman kalsın diye
// (Begin). Satır önce kilitlenir, saat sonra okunur. Saat kilitten önce okunsaydı, kilitte bekleyen
// istek geçmişte kalmış bir an ayırabilirdi.
func Reserve(ctx context.Context, db *pgxpool.Pool, channel string, ahead time.Duration) (Slot, error) {
	var s Slot
	err := db.QueryRow(ctx, `
		WITH locked AS MATERIALIZED (
			SELECT name, next_slot_at FROM channels WHERE name = $1 FOR UPDATE
		)
		UPDATE channels c SET next_slot_at = greatest(locked.next_slot_at, clock_timestamp() + $3::interval) + $2::interval
		FROM locked WHERE c.name = locked.name
		RETURNING c.next_slot_at - $2::interval, c.next_slot_at - $2::interval - clock_timestamp()`,
		channel, slotGap, ahead).Scan(&s.At, &s.Wait)
	return s, err
}

// Verdict, istekten hemen önceki son kontrolün sonucudur.
type Verdict string

const (
	Send      Verdict = "send"       // deneme satırı açıldı, istek atılabilir
	Lost      Verdict = "lost"       // mesaj artık bizim değil
	NoConsent Verdict = "no_consent" // kişi bu kanalın iznini çekmiş
	TooOld    Verdict = "too_old"    // 15 dakikası dolmuş
	Paused    Verdict = "paused"     // kanal duruyor
	Late      Verdict = "late"       // sıranın üstünden çok geçmiş, yenisi alınmalı
)

// Start, sahipliği, izni, 15 dakikayı, kanalın durup durmadığını ve sıranın geçip geçmediğini
// birlikte kontrol eder. Hepsi tutuyorsa aynı sorguda deneme satırını açar ve sahipliği yeniler.
// Send dışındaki sonuçlarda hiçbir şey yazılmaz ve istek atılmamalıdır. early, sıraya kalan
// süredir: istek o kadar beklemeden atılmaz.
func Start(ctx context.Context, db *pgxpool.Pool, m Message, slot Slot, worker string) (v Verdict, early time.Duration, err error) {
	err = db.QueryRow(ctx, `
		WITH checked AS (
			SELECT m.id, m.claim_no, CASE
				WHEN NOT CASE m.channel WHEN 'sms' THEN u.sms_consent ELSE u.email_consent END THEN 'no_consent'
				WHEN m.first_claimed_at <= clock_timestamp() - $7::interval THEN 'too_old'
				WHEN c.paused_until > clock_timestamp() THEN 'paused'
				WHEN clock_timestamp() - $3::timestamptz > $4::interval THEN 'late'
				ELSE 'send' END AS verdict
			FROM messages m JOIN users u ON u.id = m.user_id JOIN channels c ON c.name = m.channel
			WHERE m.id = $1 AND m.claim_no = $2 AND m.status = 'sending'
			FOR UPDATE OF m
		), renewed AS (
			UPDATE messages m SET claimable_at = clock_timestamp() + $5::interval
			FROM checked WHERE m.id = checked.id AND checked.verdict = 'send'
		), opened AS (
			INSERT INTO message_attempts (message_id, claim_no, worker)
			SELECT id, claim_no, $6 FROM checked WHERE verdict = 'send'
		)
		SELECT verdict, greatest($3::timestamptz - clock_timestamp(), '0') FROM checked`,
		m.ID, m.ClaimNo, slot.At, maxLate, lease, worker, maxAge).Scan(&v, &early)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lost, 0, nil
	}
	return v, early, err
}

// Release, isteği atılmamış mesajı kuyruğa geri bırakır (kanal durdu ya da worker kapanıyor).
// Hiç denenmemiş mesaj hiç alınmamış gibi olur: 15 dakikası sıfırlanır ve sıradaki eski
// yerine döner. Denenmiş mesajın süresi işlemeye devam eder. Mesaj artık bizim değilse
// hiçbir şey değişmez.
func Release(ctx context.Context, db *pgxpool.Pool, m Message) error {
	_, err := db.Exec(ctx, `
		UPDATE messages m SET
			status = CASE WHEN tried THEN 'retry_wait' ELSE 'queued' END,
			claimable_at = CASE WHEN tried THEN now() ELSE m.created_at END,
			first_claimed_at = CASE WHEN tried THEN m.first_claimed_at END
		FROM (SELECT EXISTS (SELECT FROM message_attempts WHERE message_id = $1) AS tried) AS history
		WHERE m.id = $1 AND m.claim_no = $2 AND m.status = 'sending'`, m.ID, m.ClaimNo)
	return err
}
