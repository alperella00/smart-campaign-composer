// Package queue, gönderilecek mesajları Postgres'ten alır. Kuyruk ayrı bir tablo değil,
// messages satırlarıdır (Karar 2).
package queue

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// lease, alınan mesajın sahiplik süresidir. Worker çökerse mesaj bu süre sonunda
	// başkasına açılır.
	lease = 30 * time.Second
	// maxAge, ilk alıştan sonra mesajın en fazla ne kadar deneneceğidir (Karar 6).
	maxAge = 15 * time.Minute
)

// Message, alınmış bir mesajdır. ID provider'a giden anahtardır ve hiç değişmez.
// ClaimNo her alışta artar; eski sahibi yenisinden ayırır.
type Message struct {
	ID        int64
	ClaimNo   int
	Channel   string
	Recipient string
	Subject   string
	Body      string
	Expired   bool // 15 dakikası dolmuş: istek atılmaz, End ile bitirilir
}

// Claim, kanalın sıradaki mesajını alır; alınacak mesaj yoksa ya da kanal duruyorsa false
// döner. Seçme ve sahiplenme tek sorgudur; sorgu bitince kilit ve bağlantı bırakılır,
// mesajı artık sahiplik süresi korur.
//
// SKIP LOCKED, o anda başka worker'ın aldığı satırı beklemeden atlar. Yarım kalan işler
// hiç alınmamışlardan önce gelir, çünkü onların 15 dakikası işliyor.
func Claim(ctx context.Context, db *pgxpool.Pool, channel string) (Message, bool, error) {
	rows, err := db.Query(ctx, `
		WITH next AS (
			SELECT id FROM messages
			WHERE channel = $1 AND status IN ('queued', 'retry_wait', 'sending') AND claimable_at <= now()
				AND NOT EXISTS (SELECT FROM channels WHERE name = $1 AND paused_until > now())
			ORDER BY (status = 'queued'), claimable_at, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE messages m SET
			status = 'sending',
			claim_no = m.claim_no + 1,
			claimable_at = now() + $2::interval,
			first_claimed_at = coalesce(m.first_claimed_at, now())
		FROM next WHERE m.id = next.id
		RETURNING m.id, m.claim_no, m.channel, m.recipient, m.subject, m.body,
			m.first_claimed_at <= now() - $3::interval`, channel, lease, maxAge)
	if err != nil {
		return Message{}, false, err
	}
	m, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Message])
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, false, nil
	}
	return m, err == nil, err
}
