package queue

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/provider"
)

// settingsPause, adres veya key yanlışken kanalın ne kadar duracağıdır (Karar 6).
const settingsPause = 60 * time.Second

// Reason, mesajın neden bittiğidir.
type Reason string

const (
	accepted         Reason = "accepted"
	rejected         Reason = "rejected"
	Expired          Reason = "expired"
	ConsentWithdrawn Reason = "consent_withdrawn"
)

// Finish, atılan isteğin sonucunu tek transaction'da yazar. Sırasıyla:
//
//  1. Deneme satırı doldurulur. Mesaj artık bizim olmasa da yazılır.
//  2. Cevap kanalı durduruyorsa kanal durur. Bu da sahipliğe bakmaz (Karar 3).
//  3. Mesaj hâlâ bizimse biter ya da sonraki deneme zamanını alır.
//
// Sonucu zaten yazılmış denemede hiçbir şey yapmaz; bağlantı koparsa güvenle tekrar çağrılır.
func Finish(ctx context.Context, db *pgxpool.Pool, m Message, r provider.Result, retry backoff.Policy) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var tries int
		err := tx.QueryRow(ctx, `
			UPDATE message_attempts SET finished_at = clock_timestamp(), outcome = $3,
				http_status = nullif($4, 0), error = nullif($5, ''), retry_after = nullif($6, '')
			WHERE message_id = $1 AND claim_no = $2 AND outcome IS NULL
			RETURNING (SELECT count(*) FROM message_attempts WHERE message_id = $1 AND claim_no <= $2)`,
			m.ID, m.ClaimNo, string(r.Outcome), r.Status, r.Error, r.RetryAfter).Scan(&tries)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		// Retry-After alt sınırdır: kendi aralığımız onu kısaltmaz.
		own := retry.WithJitter(tries - 1)
		wait := max(own, r.Wait)
		switch r.Next {
		case provider.PauseSettings:
			wait = max(wait, settingsPause)
			err = pause(ctx, tx, m.Channel, settingsPause, r.Error)
		case provider.PauseAccount:
			length := r.Wait
			if length == 0 {
				length = own
			}
			err = pause(ctx, tx, m.Channel, length, r.Error)
		}
		if err != nil {
			return err
		}

		s, owned, err := lockOwned(ctx, tx, m)
		if err != nil || !owned {
			return err
		}
		switch {
		case r.Next == provider.Done:
			return end(ctx, tx, m, s.campaignID, "sent", accepted)
		case r.Next == provider.GiveUp:
			return end(ctx, tx, m, s.campaignID, s.failure(), rejected)
		case wait >= s.left: // sıradaki deneme 15 dakikanın dışında kalıyor
			return end(ctx, tx, m, s.campaignID, s.failure(), Expired)
		}
		_, err = tx.Exec(ctx, `UPDATE messages SET status = 'retry_wait', claimable_at = clock_timestamp() + $2::interval
			WHERE id = $1`, m.ID, wait)
		return err
	})
}

// End, mesajı yeni istek atmadan bitirir: süresi dolmuş ya da izin çekilmiştir. Mesaj artık
// bizim değilse hiçbir şey yapmaz.
func End(ctx context.Context, db *pgxpool.Pool, m Message, reason Reason) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		s, owned, err := lockOwned(ctx, tx, m)
		if err != nil || !owned {
			return err
		}
		status := s.failure()
		if reason == ConsentWithdrawn && !s.maybeSent {
			status = "skipped"
		}
		return end(ctx, tx, m, s.campaignID, status, reason)
	})
}

type state struct {
	campaignID int64
	left       time.Duration // 15 dakikadan kalan
	maybeSent  bool          // kesin ret almamış bir deneme var, mesaj gitmiş olabilir
}

func (s state) failure() string {
	if s.maybeSent {
		return "unknown"
	}
	return "failed"
}

// lockOwned, mesaj hâlâ bu alışa aitse satırını kilitler ve durumunu okur.
func lockOwned(ctx context.Context, tx pgx.Tx, m Message) (s state, owned bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT m.campaign_id, m.first_claimed_at + $3::interval - clock_timestamp(),
			EXISTS (SELECT FROM message_attempts WHERE message_id = m.id AND outcome IS DISTINCT FROM 'rejected')
		FROM messages m WHERE m.id = $1 AND m.claim_no = $2 AND m.status = 'sending'
		FOR UPDATE`, m.ID, m.ClaimNo, maxAge).Scan(&s.campaignID, &s.left, &s.maybeSent)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	return s, err == nil, err
}

// pause kanalı durdurur. En geç biten duraklama geçerlidir, nedeni de onunla kalır.
func pause(ctx context.Context, tx pgx.Tx, channel string, length time.Duration, reason string) error {
	_, err := tx.Exec(ctx, `
		UPDATE channels SET paused_until = clock_timestamp() + $2::interval, pause_reason = $3
		WHERE name = $1 AND (paused_until IS NULL OR paused_until < clock_timestamp() + $2::interval)`,
		channel, length, reason)
	return err
}

// end mesajı bitirir, kampanyada başka mesaj kalmadıysa kampanyayı da tamamlar.
func end(ctx context.Context, tx pgx.Tx, m Message, campaignID int64, status string, reason Reason) error {
	if _, err := tx.Exec(ctx, "UPDATE messages SET status = $2, finish_reason = $3 WHERE id = $1",
		m.ID, status, string(reason)); err != nil {
		return err
	}
	// Son iki mesajı aynı anda bitiren iki worker birbirinin yazdığını göremez, ikisi de "daha
	// bitmemiş mesaj var" derdi. Kampanya satırı kilitlenince ikincisi birinciyi bekler. Kontrol
	// ayrı sorgudur: aynı sorguda olsaydı kilitten önceki hali görürdü.
	if _, err := tx.Exec(ctx, "SELECT FROM campaigns WHERE id = $1 FOR UPDATE", campaignID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE campaigns SET status = 'completed', completed_at = clock_timestamp()
		WHERE id = $1 AND status = 'sending' AND NOT EXISTS (
			SELECT FROM messages WHERE campaign_id = $1 AND status IN ('queued', 'retry_wait', 'sending'))`, campaignID)
	return err
}
