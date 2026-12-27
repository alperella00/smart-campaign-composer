package migrations_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/migrations"
)

var fast = backoff.Policy{Base: 20 * time.Millisecond, Max: 100 * time.Millisecond}

func sqlFiles(pairs ...string) fstest.MapFS {
	files := fstest.MapFS{}
	for i := 0; i < len(pairs); i += 2 {
		files[pairs[i]] = &fstest.MapFile{Data: []byte(pairs[i+1])}
	}
	return files
}

func scan[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func appliedFiles(t *testing.T, pool *pgxpool.Pool) string {
	return scan[string](t, pool, "SELECT coalesce(string_agg(name, ' ' ORDER BY name), '') FROM schema_migrations")
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	return scan[bool](t, pool, "SELECT to_regclass($1) IS NOT NULL", name)
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatalf("10 saniyede olmadı: %s", what)
}

// CREATE TABLE ikinci kez çalışsa hata verir; hatasız bitmesi her dosyanın bir kez
// çalıştığını gösterir.
func TestTenSetupsAtOnceApplyEachFileOnce(t *testing.T) {
	target := dbtest.Schema(t)
	// İlk dosya bilerek yavaş: kilit olmasa hepsi listeyi boş görüp aynı dosyaya girişirdi.
	files := sqlFiles("0001_a.sql", "SELECT pg_sleep(0.5); CREATE TABLE a (id int)", "0002_b.sql", "CREATE TABLE b (id int)")

	results := make(chan error)
	for range 10 {
		pool := dbtest.Pool(t, target)
		go func() { results <- migrations.Run(t.Context(), pool, files, fast, nil) }()
	}
	for range 10 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	pool := dbtest.Pool(t, target)
	if got := appliedFiles(t, pool); got != "0001_a.sql 0002_b.sql" {
		t.Fatalf("uygulananlar = %q", got)
	}
	eventually(t, "kilit bırakıldı", func() bool {
		return scan[int](t, pool, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'") == 0
	})
}

func TestBrokenFileLeavesNothingBehind(t *testing.T) {
	pool := dbtest.Pool(t, dbtest.Schema(t))
	files := sqlFiles("0001_a.sql", "CREATE TABLE a (id int)", "0002_b.sql", "CREATE TABLE b (id int); CREATE TABEL c (id int)")

	err := migrations.Run(t.Context(), pool, files, fast, nil)
	if err == nil || !strings.Contains(err.Error(), "0002_b.sql") {
		t.Fatalf("hata = %v, dosyanın adı bekleniyordu", err)
	}
	if got := appliedFiles(t, pool); got != "0001_a.sql" || tableExists(t, pool, "b") {
		t.Fatalf("uygulananlar = %q, b tablosu var mı = %v", got, tableExists(t, pool, "b"))
	}

	files["0002_b.sql"].Data = []byte("CREATE TABLE b (id int)")
	if err := migrations.Run(t.Context(), pool, files, fast, nil); err != nil {
		t.Fatalf("düzeltilince kaldığı yerden devam etmedi: %v", err)
	}
}

// Yoksa setup hiçbir tablo kurmadan "başarılı" bitebilirdi.
func TestNoFilesIsAnError(t *testing.T) {
	pool := dbtest.Pool(t, dbtest.Schema(t))
	if err := migrations.Run(t.Context(), pool, sqlFiles(), fast, nil); err == nil {
		t.Fatal("boş dosya listesi hata vermedi")
	}
}

func TestAppliedFilesCannotChange(t *testing.T) {
	pool := dbtest.Pool(t, dbtest.Schema(t))
	const a, b = "CREATE TABLE a (id int)", "CREATE TABLE b (id int)"
	if err := migrations.Run(t.Context(), pool, sqlFiles("0001_a.sql", a, "0003_b.sql", b), fast, nil); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		files fstest.MapFS
		want  string
	}{
		"değişen":       {sqlFiles("0001_a.sql", a, "0003_b.sql", b+" "), "0003_b.sql"},
		"silinen":       {sqlFiles("0001_a.sql", a), "0003_b.sql"},
		"araya eklenen": {sqlFiles("0001_a.sql", a, "0002_x.sql", "CREATE TABLE x (id int)", "0003_b.sql", b), "0003_b.sql"},
	} {
		t.Run(name, func(t *testing.T) {
			err := migrations.Run(t.Context(), pool, c.files, fast, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("hata = %v, içinde %s bekleniyordu", err, c.want)
			}
		})
	}
}

// İkinci dosya kilitli bir tabloyu beklerken bağlantı kopar. Hazırlık düşmemeli,
// birinci dosyayı tekrar çalıştırmamalı, ikinciyi tamamlamalı.
func TestResumesAfterConnectionLoss(t *testing.T) {
	target := dbtest.Schema(t)
	direct := dbtest.Pool(t, target)
	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Start(t)
	viaProxy := *target
	viaProxy.Host = proxy.Addr

	first := sqlFiles("0001_a.sql", "CREATE TABLE a (id int)")
	if err := migrations.Run(t.Context(), direct, first, fast, nil); err != nil {
		t.Fatal(err)
	}
	holder, err := direct.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	if _, err := holder.Exec(t.Context(), "LOCK TABLE a"); err != nil {
		t.Fatal(err)
	}

	both := sqlFiles("0001_a.sql", "CREATE TABLE a (id int)", "0002_b.sql", "CREATE TABLE b (id int); ALTER TABLE a ADD COLUMN x int")
	pool := dbtest.Pool(t, &viaProxy)
	result := make(chan error, 1)
	go func() { result <- migrations.Run(t.Context(), pool, both, fast, nil) }()
	eventually(t, "ikinci dosya kilitte bekliyor", func() bool {
		return scan[int](t, direct, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%ADD COLUMN x%'") == 1
	})

	proxy.Stop()
	if err := holder.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	proxy.Start(t)

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("hazırlık düştü: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("hazırlık toparlanmadı")
	}
	if got := appliedFiles(t, direct); got != "0001_a.sql 0002_b.sql" || !tableExists(t, direct, "b") {
		t.Fatalf("uygulananlar = %q", got)
	}
}

func TestWaitsForOtherSetupOnlyForAWhile(t *testing.T) {
	migrations.SetLockTimeout(t, 200*time.Millisecond)
	pool := dbtest.Pool(t, dbtest.Schema(t))
	other, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Release()
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_lock(14)"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = other.Exec(context.Background(), "SELECT pg_advisory_unlock(14)") }()

	err = migrations.Run(t.Context(), pool, sqlFiles(), fast, nil)
	if err == nil || !strings.Contains(err.Error(), "başka bir hazırlık") {
		t.Fatalf("hata = %v", err)
	}
}

// Gerçek tablolarımız: bozuk kaydı veritabanı da reddeder.
func TestUserTablesRejectBadRows(t *testing.T) {
	pool := dbtest.Pool(t, dbtest.Schema(t))
	if err := migrations.Run(t.Context(), pool, migrations.Composer(), fast, nil); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO users (first_name, email, phone, city, gender, sms_consent, email_consent)
		VALUES (@name, @email, @phone, @city, @gender, true, true)`
	valid := func(changes pgx.NamedArgs) pgx.NamedArgs {
		row := pgx.NamedArgs{"name": "Ayşe", "email": "a@example.com", "phone": "+900000000001", "city": "İstanbul", "gender": "female"}
		for key, value := range changes {
			row[key] = value
		}
		return row
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO cities VALUES ('İstanbul')"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), insert, valid(nil)); err != nil {
		t.Fatalf("geçerli kayıt reddedildi: %v", err)
	}
	if _, err := pool.Exec(t.Context(), insert, valid(pgx.NamedArgs{"name": nil, "gender": nil, "email": "b@example.com", "phone": "+900000000002"})); err != nil {
		t.Fatalf("ismi ve cinsiyeti boş kayıt reddedildi: %v", err)
	}

	other := pgx.NamedArgs{"email": "c@example.com", "phone": "+900000000003"}
	const notNull, foreignKey, unique, check = "23502", "23503", "23505", "23514"
	for name, c := range map[string]struct {
		column string
		value  any
		code   string
	}{
		"email yok":           {"email", nil, notNull},
		"email boş":           {"email", " ", check},
		"email tekrar":        {"email", "a@example.com", unique},
		"telefon yok":         {"phone", nil, notNull},
		"telefon boş":         {"phone", "", check},
		"telefon tekrar":      {"phone", "+900000000001", unique},
		"bilinmeyen şehir":    {"city", "Istanbul", foreignKey},
		"bilinmeyen cinsiyet": {"gender", "kadın", check},
		"boşluktan isim":      {"name", "  ", check},
	} {
		t.Run(name, func(t *testing.T) {
			row := valid(other)
			row[c.column] = c.value
			_, err := pool.Exec(t.Context(), insert, row)
			expectCode(t, err, c.code)
		})
	}
	t.Run("bilinmeyen olay", func(t *testing.T) {
		_, err := pool.Exec(t.Context(), "INSERT INTO user_events (user_id, event_type, occurred_at) SELECT id, 'refund', '2026-01-01Z' FROM users LIMIT 1")
		expectCode(t, err, check)
	})
}

func expectCode(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("hata = %v, beklenen kod %s", err, code)
	}
}
