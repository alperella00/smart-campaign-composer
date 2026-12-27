package seed_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/seed"
)

var fast = backoff.Policy{Base: 20 * time.Millisecond, Max: 100 * time.Millisecond}

var installed = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func emptyTables(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.Pool(t, dbtest.Schema(t))
	if err := migrations.Run(t.Context(), pool, migrations.Composer(), backoff.Database, nil); err != nil {
		t.Fatal(err)
	}
	return pool
}

func insert(t *testing.T, pool *pgxpool.Pool, now time.Time) error {
	t.Helper()
	conn, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	return seed.Insert(t.Context(), conn.Conn(), now)
}

func seeded(t *testing.T, now time.Time) *pgxpool.Pool {
	t.Helper()
	pool := emptyTables(t)
	if err := insert(t, pool, now); err != nil {
		t.Fatal(err)
	}
	return pool
}

func scan[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// allRows, bütün kullanıcı ve olay satırlarının özetidir; tek bir alan bile değişse değişir.
func allRows(t *testing.T, pool *pgxpool.Pool) string {
	return scan[string](t, pool, `SELECT
		(SELECT md5(string_agg(u::text, '|' ORDER BY id)) FROM users u) ||
		(SELECT md5(string_agg(e::text, '|' ORDER BY id)) FROM user_events e)`)
}

// ageAt, kitle kuralının kullanacağı hesaptır: "bugün - N yıl" doğum tarihiyle karşılaştırılır.
const ageAt = `(SELECT max(n) FROM generate_series(0, 120) n
	WHERE birth_date <= (($1::timestamptz AT TIME ZONE 'Europe/Istanbul')::date - make_interval(years => n))::date)`

func TestSecondRunChangesNothing(t *testing.T) {
	pool := seeded(t, installed)
	exec(t, pool, "UPDATE users SET sms_consent = false WHERE id = (SELECT min(id) FROM users WHERE sms_consent)")
	before := allRows(t, pool)

	if err := insert(t, pool, installed.AddDate(0, 0, 8)); err != nil {
		t.Fatal(err)
	}
	if after := allRows(t, pool); after != before {
		t.Fatal("ikinci çalıştırma satırları değiştirdi; çekilen izin geri açılmış olabilir")
	}
}

func TestSameClockGivesSameRows(t *testing.T) {
	if a, b := allRows(t, seeded(t, installed)), allRows(t, seeded(t, installed)); a != b {
		t.Fatal("aynı saatle kurulan iki veritabanı farklı")
	}
}

// Yarıda kalan yazmadan geriye hiçbir şey kalmaz, sonraki çalıştırma tam yazar.
func TestFailureHalfwayLeavesNothing(t *testing.T) {
	pool := emptyTables(t)
	exec(t, pool, "ALTER TABLE user_events ADD CONSTRAINT bozuk CHECK (event_type <> 'purchase')")
	if err := insert(t, pool, installed); err == nil {
		t.Fatal("hata bekleniyordu")
	}
	if got := scan[int](t, pool, "SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM cities)"); got != 0 {
		t.Fatalf("geriye %d satır kaldı", got)
	}
	exec(t, pool, "ALTER TABLE user_events DROP CONSTRAINT bozuk")
	if err := insert(t, pool, installed); err != nil {
		t.Fatal(err)
	}
	// id'ler atlayabilir, içerik aynı olmalı.
	const content = `SELECT md5(string_agg(concat_ws(',', first_name, email, phone, city, gender, birth_date, sms_consent, email_consent,
		(SELECT string_agg(event_type || occurred_at, ',' ORDER BY occurred_at, event_type) FROM user_events WHERE user_id = users.id)), '|' ORDER BY email)) FROM users`
	if scan[string](t, pool, content) != scan[string](t, seeded(t, installed), content) {
		t.Fatal("tekrar çalıştırınca temiz kurulumla aynı veri çıkmadı")
	}
}

func TestTenSetupsAtOnceSeedOnce(t *testing.T) {
	target := dbtest.Schema(t)
	results := make(chan error)
	for range 10 {
		pool := dbtest.Pool(t, target)
		go func() {
			results <- migrations.Run(t.Context(), pool, migrations.Composer(), backoff.Database, seed.Load)
		}()
	}
	for range 10 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if got := scan[int](t, dbtest.Pool(t, target), "SELECT count(*) FROM users"); got != 5000 {
		t.Fatalf("kullanıcı = %d, beklenen 5000", got)
	}
}

// setup'ın gerçek yolu: saati Load okur, bağlantı kullanıcılar yazıldıktan sonra kopar.
// Hazırlık düşmeden toparlanmalı ve olayları doğru ana göre bir kez yazmalı.
func TestLoadSurvivesConnectionLoss(t *testing.T) {
	target := dbtest.Schema(t)
	direct := dbtest.Pool(t, target)
	if err := migrations.Run(t.Context(), direct, migrations.Composer(), fast, nil); err != nil {
		t.Fatal(err)
	}
	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Start(t)
	viaProxy := *target
	viaProxy.Host = proxy.Addr
	query := viaProxy.Query()
	query.Set("TimeZone", "Pacific/Kiritimati") // UTC+14: saat dilimi karışırsa belli olur
	viaProxy.RawQuery = query.Encode()

	holder, err := direct.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	if _, err := holder.Exec(t.Context(), "LOCK TABLE user_events"); err != nil {
		t.Fatal(err)
	}
	before := scan[time.Time](t, direct, "SELECT now()")
	pool := dbtest.Pool(t, &viaProxy)
	result := make(chan error, 1)
	go func() { result <- migrations.Run(t.Context(), pool, migrations.Composer(), fast, seed.Load) }()
	waiting := func() bool {
		return scan[bool](t, direct, "SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%INSERT INTO user_events%')")
	}
	for deadline := time.Now().Add(10 * time.Second); !waiting(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("olay yazımı kilitte beklemedi")
		}
	}
	proxy.Stop()
	if err := holder.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	proxy.Start(t)
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("hazırlık düştü: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("hazırlık toparlanmadı")
	}
	after := scan[time.Time](t, direct, "SELECT now()")

	const counts = "SELECT (SELECT count(*) FROM users) || ' kullanıcı, ' || (SELECT count(*) FROM user_events) || ' olay'"
	const newest = "SELECT max(occurred_at) FROM user_events"
	clean := seeded(t, installed)
	if got, want := scan[string](t, direct, counts), scan[string](t, clean, counts); got != want {
		t.Fatalf("%s, beklenen %s", got, want)
	}
	clock := scan[time.Time](t, direct, newest).Add(installed.Sub(scan[time.Time](t, clean, newest)))
	if clock.Before(before) || clock.After(after) {
		t.Fatalf("Load saati %v okumuş, %v ile %v arasında olmalıydı", clock, before, after)
	}
}

// Zor saatler: çok eski, çok ileri, 29 Şubat ve Türkiye'de gece 00:30. İçeride gizlice
// bugünün saatini okuyan kod 2018 ve 2040'ta ortaya çıkar.
func TestDatesFollowTheGivenClock(t *testing.T) {
	type summary struct {
		Offsets, Ages       string // bütün olay uzaklıklarının ve bütün yaşların özeti
		Young, Middle, Old  int
		Unknown, OutOfRange int
		Future              int
	}
	measure := func(now time.Time) summary {
		pool := seeded(t, now)
		var s summary
		err := pool.QueryRow(t.Context(), `WITH ages AS (SELECT id, CASE WHEN birth_date IS NOT NULL THEN `+ageAt+` END AS age FROM users)
			SELECT (SELECT md5(string_agg(extract(epoch FROM $1::timestamptz - occurred_at)::text, '|' ORDER BY id)) FROM user_events),
			md5(string_agg(coalesce(age::text, '-'), '|' ORDER BY id)),
			count(*) FILTER (WHERE age BETWEEN 18 AND 25), count(*) FILTER (WHERE age BETWEEN 26 AND 49),
			count(*) FILTER (WHERE age BETWEEN 50 AND 75), count(*) FILTER (WHERE age IS NULL),
			count(*) FILTER (WHERE age NOT BETWEEN 18 AND 75),
			(SELECT count(*) FROM user_events WHERE occurred_at > $1) FROM ages`, now).
			Scan(&s.Offsets, &s.Ages, &s.Young, &s.Middle, &s.Old, &s.Unknown, &s.OutOfRange, &s.Future)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	want := measure(installed)
	if want.Young != 950 || want.Middle != 2375 || want.Old != 1425 || want.Unknown != 250 || want.OutOfRange != 0 || want.Future != 0 {
		t.Fatalf("yaş grupları veya tarihler yanlış: %+v", want)
	}
	for name, now := range map[string]time.Time{
		"2018":          time.Date(2018, 5, 10, 9, 0, 0, 0, time.UTC),
		"2040":          time.Date(2040, 5, 10, 9, 0, 0, 0, time.UTC),
		"29 Şubat":      time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC),
		"TR gece 00:30": time.Date(2026, 3, 14, 21, 30, 0, 0, time.UTC),
	} {
		t.Run(name, func(t *testing.T) {
			if got := measure(now); got != want {
				t.Fatalf("fark var:\n%+v\n%+v", got, want)
			}
		})
	}
}

// Oranlar Karar 13'teki gibi mi? Tek kurulum, birçok sayım.
func TestDistribution(t *testing.T) {
	pool := seeded(t, installed)
	// shoppers: kişi başına son 30 gündeki sepet ve alışveriş ile daha geniş sayılar.
	exec(t, pool, `CREATE VIEW shoppers AS SELECT u.*,
		count(e.id) FILTER (WHERE event_type = 'cart_add' AND occurred_at >= timestamptz '2026-12-27 12:00Z' - interval '720 hours') AS carts30,
		count(e.id) FILTER (WHERE event_type = 'purchase' AND occurred_at >= timestamptz '2026-12-27 12:00Z' - interval '720 hours') AS buys30,
		count(e.id) FILTER (WHERE event_type = 'purchase' AND occurred_at >= timestamptz '2026-12-27 12:00Z' - interval '2160 hours') AS buys90,
		count(e.id) FILTER (WHERE event_type = 'purchase') AS buys,
		timestamptz '2026-12-27 12:00Z' - max(occurred_at) AS last_event
		FROM users u LEFT JOIN user_events e ON e.user_id = u.id GROUP BY u.id`)

	for _, c := range []struct {
		name, where string
		want        int
	}{
		{"hepsi", "true", 5000},
		{"İstanbul", "city = 'İstanbul'", 915}, {"Ankara", "city = 'Ankara'", 343}, {"İzmir", "city = 'İzmir'", 262},
		{"Bursa", "city = 'Bursa'", 189}, {"Antalya", "city = 'Antalya'", 161}, {"Konya", "city = 'Konya'", 136},
		{"Adana", "city = 'Adana'", 133}, {"Şanlıurfa", "city = 'Şanlıurfa'", 132}, {"Gaziantep", "city = 'Gaziantep'", 129},
		{"Kocaeli", "city = 'Kocaeli'", 125}, {"Bayburt", "city = 'Bayburt'", 5},
		{"iki izin", "sms_consent AND email_consent", 2750}, {"yalnız SMS", "sms_consent AND NOT email_consent", 750},
		{"yalnız email", "NOT sms_consent AND email_consent", 1000}, {"izinsiz", "NOT sms_consent AND NOT email_consent", 500},
		{"kadın", "gender = 'female'", 2350}, {"erkek", "gender = 'male'", 2350}, {"cinsiyet boş", "gender IS NULL", 300},
		{"isim boş", "first_name IS NULL", 100}, {"doğum tarihi boş", "birth_date IS NULL", 250},
		{"sepette bıraktı, hiç almadı", "carts30 > 0 AND buys = 0", 500},
		{"sepette bıraktı, önceden aldı", "carts30 > 0 AND buys30 = 0 AND buys > 0", 500},
		{"30 günde ekledi ve aldı, sık alan değil", "carts30 > 0 AND buys30 > 0 AND buys90 < 3", 1250},
		{"90 günde en az 3", "buys90 >= 3", 500}, {"sık alan ama 30 günde almamış", "buys90 >= 3 AND buys30 = 0", 0},
		{"son olay 31-180 gün", "last_event BETWEEN interval '744 hours' AND interval '4320 hours'", 1000},
		{"son olay 181-365 gün", "last_event BETWEEN interval '4344 hours' AND interval '8760 hours'", 250},
		{"olayı yok", "last_event IS NULL", 1000},
		{"email biçimi bozuk", "email NOT LIKE '%@example.com'", 0}, {"telefon biçimi bozuk", "phone !~ '^\\+90000\\d{7}$'", 0},
	} {
		if got := scan[int](t, pool, "SELECT count(*) FROM shoppers WHERE "+c.where); got != c.want {
			t.Errorf("%s = %d, beklenen %d", c.name, got, c.want)
		}
	}

	if got := scan[int](t, pool, "SELECT count(*) FROM cities c WHERE EXISTS (SELECT FROM users WHERE city = c.name)"); got != 81 {
		t.Errorf("kullanıcısı olan il = %d, beklenen 81", got)
	}
	if got := scan[int](t, pool, "SELECT count(*) FROM users WHERE char_length(first_name) > 18"); got == 0 {
		t.Error("18 karakterden uzun isim yok, karakter sınırı hiç zorlanmaz")
	}

	const sample = "FROM shoppers WHERE city = 'İstanbul' AND carts30 > 0 AND buys30 = 0"
	sms, email := scan[int](t, pool, "SELECT count(*) "+sample+" AND sms_consent"), scan[int](t, pool, "SELECT count(*) "+sample+" AND email_consent")
	// Sayı değişirse üretilen kişiler değişmiş demektir. Bilerek yaptıysan burayı güncelle.
	if sms != 135 || email != 153 {
		t.Errorf("örnek brief: %d SMS, %d email; beklenen 135 ve 153", sms, email)
	}

	// Özellikler birbirinden bağımsız mı?
	for _, trait := range []string{"city = 'İstanbul'", "city = 'Ankara'", "city = 'İzmir'", "sms_consent", "email_consent", "sms_consent AND email_consent"} {
		sql := "SELECT 100.0::float8 * count(*) FILTER (WHERE " + trait + ") / count(*) FROM shoppers"
		overall, abandoned := scan[float64](t, pool, sql), scan[float64](t, pool, sql+" WHERE carts30 > 0 AND buys30 = 0")
		if math.Abs(overall-abandoned) > 5 {
			t.Errorf("%s: genelde %%%.1f, sepetini bırakanlarda %%%.1f", trait, overall, abandoned)
		}
	}
}
