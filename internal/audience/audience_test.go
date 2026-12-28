package audience_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/seed"
)

func emptyTables(t *testing.T) *pgxpool.Pool {
	t.Helper()
	target := dbtest.Schema(t)
	query := target.Query()
	query.Set("TimeZone", "Pacific/Kiritimati") // UTC+14: bağlantının saat dilimi sonucu değiştirmemeli
	target.RawQuery = query.Encode()
	pool := dbtest.Pool(t, target)
	if err := migrations.Run(t.Context(), pool, migrations.Composer(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	return pool
}

func parse(t *testing.T, conditions string) audience.Rule {
	t.Helper()
	rule, err := audience.Parse([]byte(`{"audience":"filtered","conditions":[` + conditions + `]}`))
	if err != nil {
		t.Fatalf("%s: %v", conditions, err)
	}
	return rule
}

// selected, kuralın seçtiği kişilerin isimlerini sıralı döner.
func selected(t *testing.T, pool *pgxpool.Pool, rule audience.Rule, now time.Time) string {
	t.Helper()
	where, args := rule.Filter(now)
	rows, err := pool.Query(t.Context(), "SELECT u.email FROM users u WHERE "+where, args)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// Kimin seçileceği tek tek bilinen küçük tablo. Saat bilerek 2018: içeride gizlice
// bugünün saatini okuyan kod burada yanlış kişileri seçer.
func TestRulesSelectTheRightPeople(t *testing.T) {
	pool := emptyTables(t)
	now := time.Date(2018, 6, 15, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	type events map[string][]time.Duration // olay -> ne kadar önce
	people := []struct {
		name, city string
		gender     any
		born       any
		events     events
	}{
		{"hic", "İstanbul", "female", "1998-01-01", nil},
		{"terk", "İstanbul", "female", "1990-01-01", events{"cart_add": {5 * day}}},
		{"aldi", "İstanbul", "male", "1960-01-01", events{"cart_add": {5 * day}, "purchase": {4 * day}}},
		{"onceden", "İstanbul", "male", "1990-01-01", events{"cart_add": {5 * day}, "purchase": {60 * day}}},
		{"alipekledi", "Ankara", "female", "1990-01-01", events{"cart_add": {4 * day}, "purchase": {20 * day}}},
		{"sik", "Ankara", nil, nil, events{"cart_add": {2 * day, 3 * day, 4 * day}, "purchase": {1 * day, 2 * day}}},
		{"sinirda", "İzmir", "male", "1990-01-01", events{"cart_add": {30 * day}}},
		{"eski", "İzmir", "male", "1990-01-01", events{"cart_add": {30*day + time.Second}}},
		{"gelecek", "İzmir", "male", "1990-01-01", events{"cart_add": {-time.Second}}},
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO cities VALUES ('İstanbul'), ('Ankara'), ('İzmir')"); err != nil {
		t.Fatal(err)
	}
	for i, p := range people {
		var id int64
		err := pool.QueryRow(t.Context(), `INSERT INTO users (email, phone, city, gender, birth_date, sms_consent, email_consent)
			VALUES ($1, $2, $3, $4, $5::text::date, true, true) RETURNING id`, p.name, fmt.Sprint(i), p.city, p.gender, p.born).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		for kind, times := range p.events {
			for _, ago := range times {
				if _, err := pool.Exec(t.Context(), "INSERT INTO user_events (user_id, event_type, occurred_at) VALUES ($1, $2, $3)", id, kind, now.Add(-ago)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	event := func(kind, op string, count, days int) string {
		return fmt.Sprintf(`{"type":"event","event":%q,"op":%q,"count":%d,"within_days":%d}`, kind, op, count, days)
	}
	cart30, noBuy30 := event("cart_add", "at_least", 1, 30), event("purchase", "at_most", 0, 30)
	for name, c := range map[string]struct{ rule, want string }{
		"case'in örnek brief'i":    {`{"type":"city","op":"in","values":["istanbul"]},` + cart30 + "," + noBuy30, "onceden terk"},
		"sınır anı dahil":          {cart30, "aldi alipekledi onceden sik sinirda terk"},
		"hiç almayan da sayılır":   {noBuy30, "eski gelecek hic onceden sinirda terk"},
		"koşulların günü karışmaz": {cart30 + "," + event("purchase", "at_most", 0, 90), "sinirda terk"},
		"3 sepet 2 alışveriş":      {event("cart_add", "at_least", 3, 30) + "," + event("purchase", "at_least", 2, 30), "sik"},
		"çarpılıp 6 sayılmaz":      {event("cart_add", "at_least", 4, 30) + "," + event("purchase", "at_least", 1, 30), ""},
		"iki şehir":                {`{"type":"city","op":"in","values":["Ankara","İzmir"]}`, "alipekledi eski gelecek sik sinirda"},
		"şehir hariç":              {`{"type":"city","op":"not_in","values":["ankara"]}`, "aldi eski gelecek hic onceden sinirda terk"},
		"iki şehir hariç":          {`{"type":"city","op":"not_in","values":["Ankara","İzmir"]}`, "aldi hic onceden terk"},
		"hariç ve olay":            {`{"type":"city","op":"not_in","values":["İstanbul"]},` + cart30, "alipekledi sik sinirda"},
		"kadın":                    {`{"type":"gender","value":"female"}`, "alipekledi hic terk"},
		"erkek":                    {`{"type":"gender","value":"male"}`, "aldi eski gelecek onceden sinirda"},
		"yalnız min":               {`{"type":"age","min":50}`, "aldi"},
		"yalnız max":               {`{"type":"age","max":25}`, "hic"},
		"min null":                 {`{"type":"age","min":null,"max":25}`, "hic"},
		"max null":                 {`{"type":"age","min":50,"max":null}`, "aldi"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := selected(t, pool, parse(t, c.rule), now); got != c.want {
				t.Fatalf("seçilen %q, beklenen %q", got, c.want)
			}
		})
	}
}

// Yaş, Türkiye'nin takvim gününe göre döner. İki grup arasında boşluk veya çakışma olmaz.
func TestAgeFollowsTurkishCalendar(t *testing.T) {
	pool := emptyTables(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO cities VALUES ('İzmir')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (email, phone, city, birth_date, sms_consent, email_consent)
		VALUES ('mart15', '1', 'İzmir', '2000-03-15', true, true), ('subat29', '2', 'İzmir', '2000-02-29', true, true)`); err != nil {
		t.Fatal(err)
	}
	young, middle := parse(t, `{"type":"age","min":18,"max":25}`), parse(t, `{"type":"age","min":26,"max":49}`)
	for _, c := range []struct {
		name          string
		now           time.Time
		young, middle string
	}{
		{"14 Mart 23:59:59", time.Date(2026, 3, 14, 20, 59, 59, 0, time.UTC), "mart15", "subat29"},
		{"15 Mart 00:30", time.Date(2026, 3, 14, 21, 30, 0, 0, time.UTC), "", "mart15 subat29"},
		{"28 Şubat", time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC), "mart15 subat29", ""},
		{"1 Mart", time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC), "mart15", "subat29"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := selected(t, pool, young, c.now); got != c.young {
				t.Errorf("18-25: %q, beklenen %q", got, c.young)
			}
			if got := selected(t, pool, middle, c.now); got != c.middle {
				t.Errorf("26-49: %q, beklenen %q", got, c.middle)
			}
		})
	}
}

func TestBadRulesAreRejected(t *testing.T) {
	filtered := func(conditions string) string { return `{"audience":"filtered","conditions":[` + conditions + `]}` }
	const city, gender = `{"type":"city","op":"in","values":["Ankara"]}`, `{"type":"gender","value":"male"}`
	event := func(fields string) string { return filtered(`{"type":"event","event":"purchase",` + fields + `}`) }

	for name, c := range map[string]struct{ rule, want string }{
		"JSON değil":               {`Tabii, işte kural:`, "okunamadı"},
		"sonda fazlalık":           {filtered(city) + ` DROP TABLE users`, "fazladan"},
		"audience yok":             {`{"conditions":[` + city + `]}`, "audience"},
		"boş filtre":               {filtered(""), "koşul sayısı 0"},
		"herkes ama koşullu":       {`{"audience":"all","conditions":[` + city + `]}`, "koşul verilemez"},
		"11 koşul":                 {filtered(strings.Repeat(city+",", 10) + city), "koşul sayısı 11"},
		"bilinmeyen üst alan":      {`{"audience":"all","sql":"SELECT 1"}`, "sql"},
		"bilinmeyen tip":           {filtered(`{"type":"sql","value":"1=1"}`), "bilinmeyen tip"},
		"şehirde SQL":              {filtered(`{"type":"city","op":"in","values":["İzmir'; DROP TABLE users; --"]}`), "bilinmeyen şehir"},
		"olayda SQL":               {filtered(`{"type":"event","event":"purchase' OR '1'='1","op":"at_least","count":1,"within_days":30}`), "bilinmeyen olay"},
		"op'ta SQL":                {event(`"op":">= 0 OR 1=1","count":1,"within_days":30`), "op"},
		"tanınmayan şehir karışık": {filtered(`{"type":"city","op":"in","values":["Ankara","Atlantis"]}`), "Atlantis"},
		"tanınmayan şehir hariç":   {filtered(`{"type":"city","op":"not_in","values":["Atlantis"]}`), "Atlantis"},
		"şehirsiz hariç":           {filtered(`{"type":"city","op":"not_in","values":[]}`), "en az bir şehir"},
		"şehirde bilinmeyen op":    {filtered(`{"type":"city","op":"at_most","values":["Ankara"]}`), "in veya not_in"},
		"hariç ve dahil birlikte":  {filtered(city + `,{"type":"city","op":"not_in","values":["İzmir"]}`), "bir kez"},
		"şehirsiz city":            {filtered(`{"type":"city","op":"in","values":[]}`), "en az bir şehir"},
		"count eksik":              {event(`"op":"at_least","within_days":30`), "count eksik"},
		"within_days eksik":        {event(`"op":"at_least","count":1`), "within_days eksik"},
		"en az 0":                  {event(`"op":"at_least","count":0,"within_days":30`), "count 0"},
		"eksi sayı":                {event(`"op":"at_most","count":-1,"within_days":30`), "count -1"},
		"101 olay":                 {event(`"op":"at_most","count":101,"within_days":30`), "count 101"},
		"0 gün":                    {event(`"op":"at_most","count":0,"within_days":0`), "within_days 0"},
		"366 gün":                  {event(`"op":"at_most","count":0,"within_days":366`), "within_days 366"},
		"sayı yerine metin":        {event(`"op":"at_least","count":"1","within_days":30`), "okunamadı"},
		"sınırsız yaş":             {filtered(`{"type":"age"}`), "min veya max"},
		"17 yaş":                   {filtered(`{"type":"age","min":17}`), "min 17"},
		"ters yaş":                 {filtered(`{"type":"age","min":40,"max":30}`), "büyük"},
		"bilinmeyen cinsiyet":      {filtered(`{"type":"gender","value":"kadın"}`), "bilinmeyen cinsiyet"},
		"cinsiyete yazılmış yaş":   {filtered(`{"type":"gender","value":"female","min":18}`), "min"},
		"iki şehir koşulu":         {filtered(city + "," + city), "bir kez"},
		"iki şehir, harf farkıyla": {filtered(city + `,{"type":"City","op":"In","values":["İzmir"]}`), "bir kez"},
		"notin yazılmış":           {filtered(`{"type":"city","op":"notin","values":["Ankara"]}`), "in veya not_in"},
		"iki yaş koşulu":           {filtered(`{"type":"age","min":18},{"type":"age","max":30}`), "bir kez"},
		"iki cinsiyet koşulu":      {filtered(gender + "," + gender), "bir kez"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := audience.Parse([]byte(c.rule))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("hata = %v, içinde %q bekleniyordu", err, c.want)
			}
		})
	}
}

// Sahte veride kanal sayıları. 135 ve 153, seed testinde ayrı yazılmış bir SQL ile de sabit.
func TestCountOnSeedData(t *testing.T) {
	pool := emptyTables(t)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err := seed.Insert(t.Context(), conn.Conn(), now); err != nil {
		t.Fatal(err)
	}
	all, err := audience.Parse([]byte(`{"audience":"all","conditions":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	everyone := audience.Reach{Matched: 5000, SMS: 3500, Email: 3750, Total: 5000, Everyone: true}
	for name, c := range map[string]struct {
		rule audience.Rule
		want audience.Reach
	}{
		"örnek brief": {parse(t, `{"type":"city","op":"in","values":["İstanbul"]},
			{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":30},
			{"type":"event","event":"purchase","op":"at_most","count":0,"within_days":30}`), audience.Reach{Matched: 200, SMS: 135, Email: 153, Total: 5000}},
		"herkes":                  {all, everyone},
		"en fazla 100 alışveriş":  {parse(t, `{"type":"event","event":"purchase","op":"at_most","count":100,"within_days":365}`), everyone},
		"doğrulanmamış boş kural": {audience.Rule{}, audience.Reach{Total: 5000}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := audience.Count(t.Context(), pool, c.rule, now)
			if err != nil || got != c.want {
				t.Fatalf("%+v (%v), beklenen %+v", got, err, c.want)
			}
		})
	}
	// "Yalnızca Ankara" ile "Ankara hariç" birbirini tamamlar: kimse iki kez veya hiç sayılmaz.
	in, err := audience.Count(t.Context(), pool, parse(t, `{"type":"city","op":"in","values":["Ankara"]}`), now)
	if err != nil {
		t.Fatal(err)
	}
	out, err := audience.Count(t.Context(), pool, parse(t, `{"type":"city","op":"not_in","values":["Ankara"]}`), now)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("yalnızca Ankara: %+v, Ankara hariç: %+v", in, out)
	if in.Matched == 0 || in.Matched+out.Matched != everyone.Matched || in.SMS+out.SMS != everyone.SMS ||
		in.Email+out.Email != everyone.Email || out.Everyone {
		t.Fatalf("yalnızca Ankara %+v, Ankara hariç %+v, toplamları %+v olmalı", in, out, everyone)
	}
	// Haiku sabit değerin harfini değiştirebilir. Kabul edilmesi yetmez, aynı kişiler
	// seçilmelidir: "Not_in" dahil etmeye, "At_most" en az saymaya dönerse kitle tersine döner.
	for lowercase, changed := range map[string]string{
		`{"type":"city","op":"not_in","values":["Ankara"]}`:                              `{"type":"City","op":"Not_in","values":["Ankara"]}`,
		`{"type":"city","op":"in","values":["Ankara"]}`:                                  `{"type":"CITY","op":"In","values":["Ankara"]}`,
		`{"type":"event","event":"purchase","op":"at_most","count":1,"within_days":90}`:  `{"type":"Event","event":"Purchase","op":"At_most","count":1,"within_days":90}`,
		`{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":30}`: `{"type":"event","event":"Cart_Add","op":"AT_LEAST","count":1,"within_days":30}`,
		`{"type":"age","min":18,"max":25}`:                                               `{"type":"Age","min":18,"max":25}`,
		`{"type":"gender","value":"female"}`:                                             `{"type":"Gender","value":"Female"}`,
	} {
		want, err := audience.Count(t.Context(), pool, parse(t, lowercase), now)
		if err != nil || want.Matched == 0 || want.Everyone {
			t.Fatalf("%s: %+v (%v)", lowercase, want, err)
		}
		got, err := audience.Count(t.Context(), pool, parse(t, changed), now)
		if err != nil || got != want {
			t.Errorf("%s: %+v (%v), beklenen %+v", changed, got, err, want)
		}
		clean, err := json.Marshal(parse(t, changed))
		if err != nil || string(clean) != `{"audience":"filtered","conditions":[`+lowercase+`]}` {
			t.Errorf("%s kaydedilen hali: %s (%v)", changed, clean, err)
		}
	}
	if raw, err := json.Marshal(audience.Rule{}); err == nil {
		t.Errorf("doğrulanmamış kural kaydedilebiliyor: %s", raw)
	}
	loud, err := audience.Parse([]byte(`{"audience":"All","conditions":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := audience.Count(t.Context(), pool, loud, now); err != nil || got != everyone {
		t.Errorf("All: %+v (%v)", got, err)
	}
	old := parse(t, `{"type":"age","min":50},{"type":"event","event":"purchase","op":"at_least","count":3,"within_days":90}`)
	if got, err := audience.Count(t.Context(), pool, old, now); err != nil || got.Matched == 0 || got.Everyone {
		t.Fatalf("50 yaş üstü sık alan: %+v (%v)", got, err)
	}
}
