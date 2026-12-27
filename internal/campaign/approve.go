package campaign

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/audience"
)

// Approval, onayın sonucudur. Aynı sürüme gelen ikinci onay da aynı sonucu alır.
type Approval struct {
	CampaignID int64     `json:"campaign_id"`
	ApprovedAt time.Time `json:"approved_at"`
	SMS        int       `json:"sms"`   // oluşan SMS sayısı
	Email      int       `json:"email"` // oluşan email sayısı
}

type recipient struct {
	ID           int64
	FirstName    *string
	City         string
	Phone        string
	Email        string
	SMSConsent   bool
	EmailConsent bool
}

// Approve, kampanyayı onaylar ve bütün mesajları kuyruğa yazar. İkisi tek transaction'dadır:
// ya hepsi olur ya hiçbiri. Yaş ve "son N gün" now'a göre hesaplanır.
func Approve(ctx context.Context, db *pgxpool.Pool, id int64, version int, confirmAll bool, now time.Time) (Approval, error) {
	var result Approval
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// FOR UPDATE satırı kilitler: aynı anda gelen onay ve düzenlemeler sıraya girer,
		// sırası gelen güncel sürümü görür.
		c, err := one(ctx, tx, "SELECT "+columns+" FROM campaigns WHERE id = $1 FOR UPDATE", id)
		if err != nil {
			return err
		}
		if c.Version != version {
			return staleVersion()
		}
		if c.Status != "draft" {
			result, err = existing(ctx, tx, c)
			return err
		}
		if c.Generating {
			return busy()
		}
		messages, err := compose(ctx, tx, c, confirmAll, now)
		if err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"},
			[]string{"campaign_id", "user_id", "channel", "recipient", "subject", "body"},
			pgx.CopyFromRows(messages)); err != nil {
			return err
		}
		c.ApprovedAt = &now
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET status = 'sending', approved_at = $2 WHERE id = $1", id, now); err != nil {
			return err
		}
		result, err = existing(ctx, tx, c)
		return err
	})
	return result, err
}

func existing(ctx context.Context, tx pgx.Tx, c Campaign) (Approval, error) {
	result := Approval{CampaignID: c.ID, ApprovedAt: *c.ApprovedAt}
	err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE channel = 'sms'), count(*) FILTER (WHERE channel = 'email')
		FROM messages WHERE campaign_id = $1`, c.ID).Scan(&result.SMS, &result.Email)
	return result, err
}

// compose kuralı ve metni kontrol eder, her alıcı için doldurulmuş mesajı hazırlar.
func compose(ctx context.Context, tx pgx.Tx, c Campaign, confirmAll bool, now time.Time) ([][]any, error) {
	if c.Rule == nil {
		return nil, notReady("Kitle belirlenmemiş")
	}
	if problems := c.problems(); len(problems) > 0 {
		return nil, notReady(problems...)
	}
	rule, err := audience.Parse(c.Rule)
	if err != nil {
		return nil, notReady("Kitle kuralı geçersiz: " + err.Error())
	}
	reach, err := audience.Count(ctx, tx, rule, now)
	if err != nil {
		return nil, err
	}
	if reach.Everyone && !confirmAll {
		return nil, &Rejection{Code: NeedsConfirmAll, Message: fmt.Sprintf("Bu kural bütün kullanıcıları (%d kişi) seçiyor, ayrıca onaylanmalı", reach.Matched)}
	}

	people, err := recipients(ctx, tx, rule, now)
	if err != nil {
		return nil, err
	}

	var messages [][]any
	sms := lengthCheck{field: "SMS", limit: maxSMS}
	subjects := lengthCheck{field: "Email konusu", limit: maxSubject}
	for _, p := range people {
		if c.SendSMS && p.SMSConsent {
			body := fill(c.SMSBody, p)
			sms.add(body)
			messages = append(messages, []any{c.ID, p.ID, "sms", p.Phone, "", body})
		}
		if c.SendEmail && p.EmailConsent {
			subject := fill(c.EmailSubject, p)
			subjects.add(subject)
			messages = append(messages, []any{c.ID, p.ID, "email", p.Email, subject, fill(c.EmailBody, p)})
		}
	}
	if tooLong := append(sms.problem(), subjects.problem()...); len(tooLong) > 0 {
		return nil, notReady(tooLong...)
	}
	if len(messages) == 0 {
		return nil, notReady("Seçilen kanallarda ulaşılabilen kimse yok")
	}
	return messages, nil
}

// recipients, kurala uyan kişileri izinleriyle döner; izni olmayanı çağıran eler.
func recipients(ctx context.Context, db queryer, rule audience.Rule, now time.Time) ([]recipient, error) {
	where, args := rule.Filter(now)
	rows, err := db.Query(ctx, `SELECT u.id, u.first_name, u.city, u.phone, u.email, u.sms_consent, u.email_consent
		FROM users u WHERE `+where+" ORDER BY u.id", args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[recipient])
}
