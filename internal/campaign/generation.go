package campaign

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/audience"
)

const (
	// En uzun üretimden (90 saniye) uzundur; api üretim ortasında çökerse kilit kendiliğinden açılır.
	generationLock = 2 * time.Minute
	releaseTimeout = 5 * time.Second
)

// Generation, kilidi alınmış bir üretimdir. Campaign, üretimin başladığı haldir.
type Generation struct {
	Campaign Campaign
	db       *pgxpool.Pool
}

// StartGeneration sürümü, durumu ve kilidi tek sorguda kontrol edip kilidi alır. Sürüm
// artmaz: başarısız üretimden sonra ekrandaki sürüm geçerli kalır.
func StartGeneration(ctx context.Context, db *pgxpool.Pool, id int64, version int) (Generation, error) {
	c, err := one(ctx, db, `UPDATE campaigns SET
			generation_no = generation_no + 1, generating_until = clock_timestamp() + $3::interval
		WHERE id = $1 AND version = $2 AND status = 'draft' AND NOT `+generating+` RETURNING `+columns,
		id, version, generationLock)
	if isNotFound(err) {
		err = whyUnchanged(ctx, db, id, version)
	}
	return Generation{Campaign: c, db: db}, err
}

// Text, üretilen metindir. nil bırakılan alan olduğu gibi kalır.
type Text struct {
	SMSBody, EmailSubject, EmailBody *string
}

// SaveText üretilen metni kaydeder ve kilidi açar.
func (g Generation) SaveText(ctx context.Context, t Text) (Campaign, error) {
	return g.save(ctx, nil, nil, t)
}

// SaveBrief yeni brief'i ve kuralını kaydeder, eski metinleri siler ve kilidi açar.
// Kural doğrulanmış tiptedir; Claude'un ham cevabı buraya verilemez.
func (g Generation) SaveBrief(ctx context.Context, brief string, rule audience.Rule) (Campaign, error) {
	raw, err := json.Marshal(rule)
	if err != nil {
		return Campaign{}, err
	}
	empty := ""
	return g.save(ctx, &brief, raw, Text{&empty, &empty, &empty})
}

// save yalnızca kampanya üretimin başladığı haldeyse yazar. Kilidin süresi dolduysa araya
// giren olabilir: generation_no yeni üretimi, version düzenlemeyi, status onayı yakalar.
func (g Generation) save(ctx context.Context, brief *string, rule []byte, t Text) (Campaign, error) {
	c, err := one(ctx, g.db, `UPDATE campaigns SET
			brief = coalesce($4, brief), rule = coalesce($5, rule), sms_body = coalesce($6, sms_body),
			email_subject = coalesce($7, email_subject), email_body = coalesce($8, email_body),
			version = version + 1, generating_until = NULL
		WHERE id = $1 AND generation_no = $2 AND version = $3 AND status = 'draft' RETURNING `+columns,
		g.Campaign.ID, g.Campaign.GenerationNo, g.Campaign.Version, brief, rule, t.SMSBody, t.EmailSubject, t.EmailBody)
	if isNotFound(err) {
		err = whyUnchanged(ctx, g.db, g.Campaign.ID, g.Campaign.Version)
	}
	return c, err
}

// Release kilidi açar; kilit yeni bir üretime geçtiyse ona dokunmaz. Tarayıcı kapanınca
// ctx iptal olur, kilit yine de açılmalıdır.
func (g Generation) Release(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	_, err := g.db.Exec(ctx, "UPDATE campaigns SET generating_until = NULL WHERE id = $1 AND generation_no = $2",
		g.Campaign.ID, g.Campaign.GenerationNo)
	return err
}
