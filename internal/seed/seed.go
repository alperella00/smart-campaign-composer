// Package seed, sahte kullanıcıları ve alışveriş geçmişlerini yazar (Karar 13).
package seed

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"smart-campaign-composer/internal/city"
)

// Load saati bir kez Postgres'ten okur ve veriyi o ana göre yazar.
func Load(ctx context.Context, conn *pgx.Conn) error {
	var now time.Time
	if err := conn.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return err
	}
	return Insert(ctx, conn, now)
}

// Insert, veriyi verilen ana göre tek transaction'da yazar; ya hepsi vardır ya hiçbiri.
// Kullanıcı varsa hiçbir şeye dokunmaz, yoksa çekilen izin geri açılırdı.
func Insert(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users)").Scan(&exists); err != nil {
			return err
		}
		if exists {
			slog.Info("sahte veri zaten var, dokunulmadı")
			return nil
		}
		all := people()
		if err := insertCities(ctx, tx); err != nil {
			return err
		}
		if err := insertUsers(ctx, tx, all, now); err != nil {
			return err
		}
		events, err := insertEvents(ctx, tx, all, now)
		if err != nil {
			return err
		}
		slog.Info("sahte veri yazıldı", "kullanıcı", len(all), "olay", events)
		return nil
	})
}

func insertCities(ctx context.Context, tx pgx.Tx) error {
	var names []string
	for _, c := range city.All() {
		names = append(names, c.Name)
	}
	_, err := tx.Exec(ctx, "INSERT INTO cities (name) SELECT unnest($1::text[])", names)
	return err
}

// insertUsers, değerleri sütun sütun dizi olarak yollar; 5.000 kayıt tek komutta yazılır.
// Doğum tarihini Postgres hesaplar: Türkiye'deki bugünden yaş kadar yıl ve son doğum
// gününden beri geçen gün kadar geri gider.
func insertUsers(ctx context.Context, tx pgx.Tx, all []person, now time.Time) error {
	n := len(all)
	names, genders, ages := make([]*string, n), make([]*string, n), make([]*int, n)
	emails, phones, cities := make([]string, n), make([]string, n), make([]string, n)
	sinceBirthday := make([]int, n)
	sms, email := make([]bool, n), make([]bool, n)
	for i, p := range all {
		names[i], genders[i], ages[i] = p.firstName, p.gender, p.age
		emails[i], phones[i], cities[i] = p.email, p.phone, p.city
		sinceBirthday[i], sms[i], email[i] = p.sinceBirthday, p.smsConsent, p.emailConsent
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO users (first_name, email, phone, city, gender, birth_date, sms_consent, email_consent)
		SELECT p.first_name, p.email, p.phone, p.city, p.gender,
		       ((($1::timestamptz AT TIME ZONE 'Europe/Istanbul')::date
		         - make_interval(years => p.age))::date - p.since_birthday),
		       p.sms, p.email_ok
		FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::int[], $8::int[], $9::bool[], $10::bool[])
		     WITH ORDINALITY AS p (first_name, email, phone, city, gender, age, since_birthday, sms, email_ok, position)
		ORDER BY p.position`,
		now, names, emails, phones, cities, genders, ages, sinceBirthday, sms, email)
	return err
}

func insertEvents(ctx context.Context, tx pgx.Tx, all []person, now time.Time) (int64, error) {
	var emails, kinds []string
	var times []time.Time
	for _, p := range all {
		for _, e := range p.events {
			emails, kinds, times = append(emails, p.email), append(kinds, e.kind), append(times, now.Add(-e.ago))
		}
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO user_events (user_id, event_type, occurred_at)
		SELECT u.id, e.kind, e.occurred_at
		FROM unnest($1::text[], $2::text[], $3::timestamptz[]) WITH ORDINALITY AS e (email, kind, occurred_at, position)
		JOIN users u USING (email)
		ORDER BY e.position`, emails, kinds, times)
	return tag.RowsAffected(), err
}
