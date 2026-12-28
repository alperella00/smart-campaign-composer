package campaign

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Recent, açılış sayfasındaki listenin bir satırıdır (Karar 10).
type Recent struct {
	ID         int64      `json:"id"`
	Brief      string     `json:"brief"` // yalnızca başı
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ApprovedAt *time.Time `json:"approved_at"`
	SMSSent    int        `json:"sms_sent"`
	SMSTotal   int        `json:"sms_total"`
	EmailSent  int        `json:"email_sent"`
	EmailTotal int        `json:"email_total"`
}

// ListRecent son 20 kampanyayı döner, en yenisi üsttedir. Sayılar messages'tan okunur; tek
// sorgu olduğu için durum ve sayılar aynı andandır.
func ListRecent(ctx context.Context, db *pgxpool.Pool) ([]Recent, error) {
	rows, err := db.Query(ctx, `SELECT c.id, left(c.brief, 200), c.status, c.created_at, c.approved_at,
			count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'sent'), count(*) FILTER (WHERE m.channel = 'sms'),
			count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'sent'), count(*) FILTER (WHERE m.channel = 'email')
		FROM (SELECT * FROM campaigns ORDER BY id DESC LIMIT 20) AS c
		LEFT JOIN messages m ON m.campaign_id = c.id
		GROUP BY c.id, c.brief, c.status, c.created_at, c.approved_at
		ORDER BY c.id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Recent])
}
