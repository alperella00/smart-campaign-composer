package campaign

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/audience"
)

// MessageStatuses, tablodaki bütün mesaj durumlarıdır (Postgres dizisi olarak). Hiç mesajı
// olmayan durum da 0 olarak görünsün diye yazılıdır.
const MessageStatuses = `{queued,retry_wait,sending,sent,failed,unknown,skipped}`

// View, ekranın ihtiyacı olan her şeydir: sayfa yalnızca bununla baştan kurulabilir.
type View struct {
	Edited
	// Reach yalnızca taslakta vardır. Onaydan sonra kişiler bellidir, Messages'tan okunur.
	Reach *audience.Reach `json:"reach"`
	// Previews da yalnızca taslakta vardır.
	Previews map[string]Preview `json:"previews"`
	// Messages: kanal → durum → mesaj sayısı.
	Messages map[string]map[string]int `json:"messages"`
	// Paused: şu an duran kanallar (Karar 6). Duran kanal yoksa boştur.
	Paused map[string]Pause `json:"paused"`
}

// Pause süresince kanaldan yeni istek atılmaz, süre dolunca gönderim kendiliğinden sürer.
type Pause struct {
	Until  time.Time `json:"until"`
	Reason string    `json:"reason"` // provider'ın cevabı
}

// Load kampanyanın güncel halini okur. Bütün sorgular veritabanının aynı anını görür; yoksa
// arada biten kampanya "gönderiliyor" yazarken bekleyen mesajı kalmamış görünebilirdi.
func Load(ctx context.Context, db *pgxpool.Pool, id int64, now time.Time) (View, error) {
	var view View
	err := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		c, err := one(ctx, tx, "SELECT "+columns+" FROM campaigns WHERE id = $1", id)
		if err != nil {
			return err
		}
		view.Edited = c.Checked()
		if view.Messages, err = countMessages(ctx, tx, id); err != nil {
			return err
		}
		if view.Paused, err = pauses(ctx, tx); err != nil {
			return err
		}
		if c.Status != "draft" || c.Rule == nil {
			return nil
		}
		rule, err := audience.Parse(c.Rule)
		if err != nil {
			return err
		}
		reach, err := audience.Count(ctx, tx, rule, now)
		if err != nil {
			return err
		}
		view.Reach = &reach
		view.Previews, err = Previews(ctx, tx, rule, now)
		return err
	})
	return view, err
}

func pauses(ctx context.Context, tx pgx.Tx) (map[string]Pause, error) {
	rows, err := tx.Query(ctx, "SELECT name, paused_until, pause_reason FROM channels WHERE paused_until > now()")
	if err != nil {
		return nil, err
	}
	found := map[string]Pause{}
	var channel string
	var p Pause
	_, err = pgx.ForEachRow(rows, []any{&channel, &p.Until, &p.Reason}, func() error {
		found[channel] = p
		return nil
	})
	return found, err
}

func countMessages(ctx context.Context, tx pgx.Tx, id int64) (map[string]map[string]int, error) {
	rows, err := tx.Query(ctx, `SELECT c.name, s.status, count(m.id)
		FROM channels c
		CROSS JOIN unnest($2::text[]) AS s (status)
		LEFT JOIN messages m ON m.campaign_id = $1 AND m.channel = c.name AND m.status = s.status
		GROUP BY 1, 2`, id, MessageStatuses)
	if err != nil {
		return nil, err
	}
	counts := map[string]map[string]int{}
	var channel, status string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&channel, &status, &n}, func() error {
		if counts[channel] == nil {
			counts[channel] = map[string]int{}
		}
		counts[channel][status] = n
		return nil
	})
	return counts, err
}
