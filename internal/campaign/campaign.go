// Package campaign, kampanya taslağını düzenler ve onaylar (Karar 7, 8, 16).
package campaign

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Campaign struct {
	ID           int64      `json:"id"`
	Brief        string     `json:"brief"`
	Rule         []byte     `json:"-"`
	SendSMS      bool       `json:"send_sms"`
	SendEmail    bool       `json:"send_email"`
	SMSBody      string     `json:"sms_body"`
	EmailSubject string     `json:"email_subject"`
	EmailBody    string     `json:"email_body"`
	Version      int        `json:"version"`
	Status       string     `json:"status"`
	ApprovedAt   *time.Time `json:"approved_at"`
	GenerationNo int        `json:"-"`
	Generating   bool       `json:"-"` // Claude şu an bu kampanya için çalışıyor
}

const (
	// generating, süresi dolmamış üretim kilididir; saat veritabanınındır.
	generating = `coalesce(generating_until > clock_timestamp(), false)`
	columns    = `id, brief, rule, send_sms, send_email, sms_body, email_subject, email_body, version, status, approved_at, generation_no, ` + generating
)

// Code, isteğin neden reddedildiğidir; HTTP katmanı bunu durum koduna çevirir.
type Code string

const (
	NotFound        Code = "not_found"
	StaleVersion    Code = "stale_version"
	AlreadyApproved Code = "already_approved"
	NeedsConfirmAll Code = "needs_confirm_all"
	NotReady        Code = "not_ready"
	Busy            Code = "generating"
	BadInput        Code = "bad_input"
)

// Rejection, kullanıcıya gösterilecek ret nedenidir. Beklenmeyen hatalar bu tipte değildir.
type Rejection struct {
	Code     Code     `json:"code"`
	Message  string   `json:"error"`
	Problems []string `json:"problems,omitempty"`
}

func (r *Rejection) Error() string { return r.Message }

func notReady(problems ...string) *Rejection {
	return &Rejection{NotReady, "Kampanya onaya hazır değil", problems}
}

func staleVersion() *Rejection {
	return &Rejection{Code: StaleVersion, Message: "Kampanya siz bakarken değişti, güncel halini görün"}
}

func busy() *Rejection {
	return &Rejection{Code: Busy, Message: "Metin üretiliyor, bitmesini bekleyin"}
}

// Edit, düzenleme isteğidir. nil bırakılan alan olduğu gibi kalır.
type Edit struct {
	Version      int     `json:"version"` // pazarlamacının ekranında gördüğü sürüm
	SendSMS      *bool   `json:"send_sms"`
	SendEmail    *bool   `json:"send_email"`
	SMSBody      *string `json:"sms_body"`
	EmailSubject *string `json:"email_subject"`
	EmailBody    *string `json:"email_body"`
}

// Edited, kaydedilen taslak ve metindeki sorunlardır. Hatalı taslak da kaydedilir,
// yarım iş kaybolmaz; Problems onayı durdurur, Warnings durdurmaz.
type Edited struct {
	Campaign
	Problems []string `json:"problems"`
	Warnings []string `json:"warnings"`
}

// Update taslağı değiştirir. Koşullar UPDATE'in içindedir: arada onaylanan, başka sekmede
// değişen veya metni üretilen kampanyaya yazılmaz.
func Update(ctx context.Context, db *pgxpool.Pool, id int64, e Edit) (Edited, error) {
	c, err := one(ctx, db, `UPDATE campaigns SET
			send_sms = coalesce($3, send_sms), send_email = coalesce($4, send_email),
			sms_body = coalesce($5, sms_body), email_subject = coalesce($6, email_subject),
			email_body = coalesce($7, email_body), version = version + 1
		WHERE id = $1 AND version = $2 AND status = 'draft' AND NOT `+generating+` RETURNING `+columns,
		id, e.Version, e.SendSMS, e.SendEmail, e.SMSBody, e.EmailSubject, e.EmailBody)
	if err == nil {
		return Edited{Campaign: c, Problems: c.problems(), Warnings: c.warnings()}, nil
	}
	if !isNotFound(err) {
		return Edited{}, err
	}
	return Edited{}, whyUnchanged(ctx, db, id, e.Version)
}

// whyUnchanged, koşullu UPDATE hiçbir satırı değiştirmeyince nedenini bulur.
func whyUnchanged(ctx context.Context, db *pgxpool.Pool, id int64, version int) error {
	c, err := one(ctx, db, "SELECT "+columns+" FROM campaigns WHERE id = $1", id)
	switch {
	case err != nil:
		return err
	case c.Status != "draft":
		return &Rejection{Code: AlreadyApproved, Message: "Onaylanan kampanya değiştirilemez"}
	case c.Version != version:
		return staleVersion()
	}
	// Geriye üretim kalır. Kilit az önce açılmış da olabilir; Generating'e bakılmaz,
	// yoksa hiçbir neden bulunamazdı.
	return busy()
}

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func one(ctx context.Context, db queryer, sql string, args ...any) (Campaign, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return Campaign{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Campaign])
	if errors.Is(err, pgx.ErrNoRows) {
		return Campaign{}, &Rejection{Code: NotFound, Message: "Kampanya bulunamadı"}
	}
	return c, err
}

func isNotFound(err error) bool {
	var rejection *Rejection
	return errors.As(err, &rejection) && rejection.Code == NotFound
}
