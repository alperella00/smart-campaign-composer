package audience

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// query koşulların SQL'ini biriktirir. Kuraldan gelen değerler SQL metnine hiç yazılmaz;
// metinde yalnızca @rule_1 gibi bir yer tutucu olur, değer ayrı gider.
type query struct {
	now  time.Time
	args pgx.NamedArgs
}

func (q *query) arg(value any) string {
	name := fmt.Sprintf("rule_%d", len(q.args)+1)
	q.args[name] = value
	return "@" + name
}

// Filter, users tablosunun u takma adıyla kullanıldığı bir sorgunun WHERE koşulunu verir.
// Sayım ve onay aynı filtreyi kullanır, yoksa ekrandaki sayı ile gönderilen ayrışırdı.
func (r Rule) Filter(now time.Time) (string, pgx.NamedArgs) {
	if r.audience == everyone {
		return "true", pgx.NamedArgs{}
	}
	q := &query{now: now, args: pgx.NamedArgs{}}
	parts := make([]string, len(r.conditions))
	for i, c := range r.conditions {
		parts[i] = c.sql(q)
	}
	if len(parts) == 0 {
		return "false", q.args // Parse'tan geçmemiş boş kural kimseyi seçmez
	}
	return strings.Join(parts, " AND "), q.args
}

// Şehir her kullanıcıda dolu olduğu için "hariç" kimseyi NULL yüzünden kaybetmez.
func (c *cityCondition) sql(q *query) string {
	if c.Op == "not_in" {
		return "u.city <> ALL(" + q.arg(c.Values) + "::text[])"
	}
	return "u.city = ANY(" + q.arg(c.Values) + "::text[])"
}

// Her olay koşulu kendi alt sorgusunda sayılır; birleştirilseydi 3 sepet ve 2 alışveriş
// 6 satır olurdu. Olayı olmayan kişinin sayısı 0 çıkar.
func (c *eventCondition) sql(q *query) string {
	compare := ">="
	if c.Op == "at_most" {
		compare = "<="
	}
	from := q.now.Add(-time.Duration(*c.WithinDays) * 24 * time.Hour)
	return fmt.Sprintf(`(SELECT count(*) FROM user_events e WHERE e.user_id = u.id AND e.event_type = %s
		AND e.occurred_at BETWEEN %s::timestamptz AND %s::timestamptz) %s %s`,
		q.arg(c.Event), q.arg(from), q.arg(q.now), compare, q.arg(*c.Count))
}

// En az N yaş: N yıl önce bugün veya daha önce doğmuş. En fazla N yaş: N+1 yıl önce
// bugünden sonra doğmuş. Doğum tarihi boş olan iki karşılaştırmaya da uymaz.
func (c *ageCondition) sql(q *query) string {
	bornBefore := func(age int) string {
		return fmt.Sprintf("((%s::timestamptz AT TIME ZONE 'Europe/Istanbul')::date - make_interval(years => %s))::date",
			q.arg(q.now), q.arg(age))
	}
	var parts []string
	if c.Min != nil {
		parts = append(parts, "u.birth_date <= "+bornBefore(*c.Min))
	}
	if c.Max != nil {
		parts = append(parts, "u.birth_date > "+bornBefore(*c.Max+1))
	}
	return strings.Join(parts, " AND ")
}

func (c *genderCondition) sql(q *query) string {
	return "u.gender = " + q.arg(c.Value)
}

// Reach, kuralın kaç kişiye ulaştığıdır.
type Reach struct {
	Matched int `json:"matched"` // kurala uyan, izinler düşülmeden
	SMS     int `json:"sms"`     // kurala uyan ve SMS izni olan
	Email   int `json:"email"`
	Total   int `json:"total"` // bütün kullanıcılar
	// Everyone: kural bütün kullanıcıları seçiyor, onayda confirm_all gerekir.
	Everyone bool `json:"everyone"`
}

// Queryer, hem havuz hem transaction ile sayabilmek içindir.
type Queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Count, kuralı verilen ana göre sayar.
func Count(ctx context.Context, db Queryer, rule Rule, now time.Time) (Reach, error) {
	where, args := rule.Filter(now)
	var reach Reach
	err := db.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE u.sms_consent), count(*) FILTER (WHERE u.email_consent),
		       (SELECT count(*) FROM users)
		FROM users u WHERE `+where, args).
		Scan(&reach.Matched, &reach.SMS, &reach.Email, &reach.Total)
	reach.Everyone = reach.Matched == reach.Total
	return reach, err
}
