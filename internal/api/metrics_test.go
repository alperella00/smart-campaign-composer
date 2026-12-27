package api_test

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/dbtest"
)

func (f fixture) metrics() (status int, body string) {
	f.t.Helper()
	res, err := http.Get(f.url + "/metrics")
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return res.StatusCode, string(raw)
}

// expectMetrics satırların aynen yazıldığını kontrol eder.
func (f fixture) expectMetrics(lines ...string) {
	f.t.Helper()
	status, body := f.metrics()
	for _, line := range lines {
		if status != 200 || !strings.Contains(body, "\n"+line+"\n") {
			f.t.Errorf("%q satırı yok (%d):\n%s", line, status, body)
		}
	}
}

// message durumu verilen bir mesaj ekler, numarasını döner.
func (f fixture) message(channel, status string) (id int64) {
	f.t.Helper()
	err := f.db.QueryRow(f.t.Context(), `
		WITH c AS (INSERT INTO campaigns (brief) VALUES ('test') RETURNING id)
		INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body, status, first_claimed_at, finish_reason)
		SELECT id, 1, $1, 'x', '', 'x', $2, CASE WHEN $2 <> 'queued' THEN now() END,
			CASE $2 WHEN 'sent' THEN 'accepted' WHEN 'failed' THEN 'rejected' WHEN 'unknown' THEN 'expired'
				WHEN 'skipped' THEN 'consent_withdrawn' END
		FROM c RETURNING id`, channel, status).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

// attempt bir deneme satırı ekler. code 0 ise cevap gelmemiştir; outcome boşsa deneme sürüyordur.
func (f fixture) attempt(id int64, claim int, outcome string, code int, ago string) {
	f.t.Helper()
	f.exec(`INSERT INTO message_attempts (message_id, claim_no, worker, started_at, finished_at, outcome, http_status)
		VALUES ($1, $2, 'w', now() - $5::text::interval, CASE WHEN $3 <> '' THEN now() END, nullif($3, ''), nullif($4, 0))`,
		id, claim, outcome, code, ago)
}

// Hiçbir şey olmamışken de bütün satırlar vardır; biçim bütünüyle burada görülür.
func TestMetricsWhenNothingHappened(t *testing.T) {
	f, _ := setup(t)
	status, body := f.metrics()
	const want = `# HELP composer_messages Kanal ve duruma göre mesaj sayısı.
# TYPE composer_messages gauge
composer_messages{channel="email",status="failed"} 0
composer_messages{channel="email",status="queued"} 0
composer_messages{channel="email",status="retry_wait"} 0
composer_messages{channel="email",status="sending"} 0
composer_messages{channel="email",status="sent"} 0
composer_messages{channel="email",status="skipped"} 0
composer_messages{channel="email",status="unknown"} 0
composer_messages{channel="sms",status="failed"} 0
composer_messages{channel="sms",status="queued"} 0
composer_messages{channel="sms",status="retry_wait"} 0
composer_messages{channel="sms",status="sending"} 0
composer_messages{channel="sms",status="sent"} 0
composer_messages{channel="sms",status="skipped"} 0
composer_messages{channel="sms",status="unknown"} 0
# HELP composer_send_attempts_total Biten gönderim denemeleri, provider'ın cevap koduna göre. Cevap gelmediyse none.
# TYPE composer_send_attempts_total counter
composer_send_attempts_total{channel="email",code="429"} 0
composer_send_attempts_total{channel="sms",code="429"} 0
# HELP composer_send_retries_total Biten denemelerden tekrar olanlar.
# TYPE composer_send_retries_total counter
composer_send_retries_total{channel="email"} 0
composer_send_retries_total{channel="sms"} 0
# HELP composer_send_requests_per_second Son 10 saniyede atılan bütün isteklerin saniyelik ortalaması.
# TYPE composer_send_requests_per_second gauge
composer_send_requests_per_second{channel="email"} 0
composer_send_requests_per_second{channel="sms"} 0
# HELP composer_queue_oldest_age_seconds Kuyrukta bekleyen (queued, retry_wait) en eski mesajın yaşı. Bekleyen yoksa 0.
# TYPE composer_queue_oldest_age_seconds gauge
composer_queue_oldest_age_seconds{channel="email"} 0
composer_queue_oldest_age_seconds{channel="sms"} 0
# HELP composer_channel_paused_until_timestamp_seconds Kanal duraklatıldıysa bitiş zamanı (Unix saniyesi). Duraklatılmadıysa 0.
# TYPE composer_channel_paused_until_timestamp_seconds gauge
composer_channel_paused_until_timestamp_seconds{channel="email"} 0
composer_channel_paused_until_timestamp_seconds{channel="sms"} 0
# HELP composer_llm_duration_seconds Claude işlerinin sayısı ve toplam süresi. Bir iş, bir kitle veya bir kanal metnidir.
# TYPE composer_llm_duration_seconds summary
composer_llm_duration_seconds_sum{status="ok"} 0
composer_llm_duration_seconds_count{status="ok"} 0
composer_llm_duration_seconds_sum{status="corrected"} 0
composer_llm_duration_seconds_count{status="corrected"} 0
composer_llm_duration_seconds_sum{status="invalid"} 0
composer_llm_duration_seconds_count{status="invalid"} 0
composer_llm_duration_seconds_sum{status="error"} 0
composer_llm_duration_seconds_count{status="error"} 0
`
	if status != 200 || body != want {
		t.Fatalf("%d:\n%s", status, body)
	}
}

// Tablonun izin verdiği her durum sayılır; yeni bir durum eklenirse bu test hatırlatır.
func TestMetricsCountEveryStatus(t *testing.T) {
	f, _ := setup(t)
	var allowed string
	if err := f.db.QueryRow(t.Context(), `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'messages'::regclass AND conname = 'messages_status_check'`).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	statuses := regexp.MustCompile(`'(\w+)'`).FindAllStringSubmatch(allowed, -1)
	if len(statuses) != 7 {
		t.Fatalf("tablodaki durumlar: %s", allowed)
	}
	for i, s := range statuses {
		for range i + 1 { // her durumdan farklı sayıda
			f.message("sms", s[1])
		}
	}
	for i, s := range statuses {
		f.expectMetrics(`composer_messages{channel="sms",status="`+s[1]+`"} `+string(rune('1'+i)),
			`composer_messages{channel="email",status="`+s[1]+`"} 0`)
	}
}

func TestAttemptMetrics(t *testing.T) {
	f, _ := setup(t)
	limited, dropped, old, email := f.message("sms", "sent"), f.message("sms", "unknown"), f.message("sms", "failed"), f.message("email", "sending")
	f.attempt(limited, 1, "rejected", 429, "9 seconds")
	f.attempt(limited, 2, "rejected", 429, "5 seconds")
	f.attempt(limited, 4, "accepted", 200, "1 second") // 3. alışta istek atılmamış
	f.attempt(dropped, 1, "uncertain", 0, "2 seconds")
	f.attempt(old, 2, "rejected", 400, "11 seconds") // ilk alışta kanal durmuş, istek atılmamış: tekrar değil
	f.attempt(email, 1, "", 0, "1 second")           // yolda
	f.expectMetrics(
		`composer_send_attempts_total{channel="sms",code="200"} 1`,
		`composer_send_attempts_total{channel="sms",code="400"} 1`,
		`composer_send_attempts_total{channel="sms",code="429"} 2`,
		`composer_send_attempts_total{channel="sms",code="none"} 1`,
		`composer_send_attempts_total{channel="email",code="429"} 0`,
		`composer_send_retries_total{channel="sms"} 2`,
		`composer_send_retries_total{channel="email"} 0`,
		// 429 alanlar ve yoldaki istek hıza girer, 11 saniye önceki girmez.
		`composer_send_requests_per_second{channel="sms"} 0.4`,
		`composer_send_requests_per_second{channel="email"} 0.1`,
	)
	if _, body := f.metrics(); strings.Contains(body, `channel="email",code="none"`) {
		t.Errorf("bitmemiş deneme sayaca girdi:\n%s", body)
	}
}

// Açık satır silinince hiçbir "_total" azalmaz. İkinci mesajda silen, işi başkasına geçmiş
// eski worker'dır: kendi satırını yeni deneme bittikten sonra siler.
func TestCountersNeverGoBack(t *testing.T) {
	f, _ := setup(t)
	total := func() (lines string) {
		_, body := f.metrics()
		for line := range strings.Lines(body) {
			if strings.HasPrefix(line, "composer_") && strings.Contains(line, "_total{") {
				lines += line
			}
		}
		return lines
	}
	first, second := f.message("sms", "sending"), f.message("sms", "sent")
	f.attempt(first, 1, "", 0, "1 second")
	f.attempt(second, 1, "", 0, "40 seconds")
	f.attempt(second, 2, "accepted", 200, "1 second")
	before := total()
	if !strings.Contains(before, `code="200"} 1`) {
		t.Fatalf("biten deneme sayılmadı:\n%s", before)
	}
	f.exec("DELETE FROM message_attempts WHERE outcome IS NULL") // queue.cancelAttempt
	if after := total(); after != before {
		t.Fatalf("sayaç değişti\nönce:\n%s\nsonra:\n%s", before, after)
	}
}

func TestQueueAndPauseMetrics(t *testing.T) {
	f, _ := setup(t)
	waiting, retrying, done := f.message("sms", "queued"), f.message("email", "retry_wait"), f.message("sms", "sent")
	age := func(id int64, ago string) {
		f.exec("UPDATE messages SET created_at = now() - $2::text::interval WHERE id = $1", id, ago)
	}
	age(waiting, "100 seconds")
	age(retrying, "200 seconds")
	age(done, "1 hour") // bitti, beklemiyor
	f.exec(`UPDATE channels SET paused_until = '2100-01-01T00:00:00Z', pause_reason = 'test' WHERE name = 'sms'`)
	f.exec(`UPDATE channels SET paused_until = now() - interval '1 second', pause_reason = 'test' WHERE name = 'email'`)
	f.expectMetrics(
		`composer_channel_paused_until_timestamp_seconds{channel="sms"} 4102444800`,
		`composer_channel_paused_until_timestamp_seconds{channel="email"} 0`,
	)
	_, body := f.metrics()
	for _, want := range []string{`oldest_age_seconds\{channel="sms"\} 10\d(\.\d+)?\n`, `oldest_age_seconds\{channel="email"\} 20\d(\.\d+)?\n`} {
		if !regexp.MustCompile(want).MatchString(body) {
			t.Errorf("%s yok:\n%s", want, body)
		}
	}
}

// Veritabanı yokken 0 yazmak "kuyruk boş" demek olurdu.
func TestMetricsWithoutDatabase(t *testing.T) {
	f, target := setup(t)
	proxy := dbtest.NewProxy(t, target.Host)
	proxy.Start(t)
	throughProxy := *target
	throughProxy.Host = proxy.Addr
	fake := claude(t, says(`{"status":"ok","question":null,"audience":"all","conditions":[]}`))
	f.url = serve(t, dbtest.Pool(t, &throughProxy), func(s *api.Server) { s.LLM = fake.model })
	f.create("Herkese duyuru")
	const counted = `composer_llm_duration_seconds_count{status="ok"} 1`
	f.expectMetrics(counted)

	proxy.Stop()
	if status, body := f.metrics(); status != 503 || strings.Contains(body, "composer_") {
		t.Fatalf("%d:\n%s", status, body)
	}
	proxy.Start(t)
	deadline := time.Now().Add(5 * time.Second)
	for status := 0; status != 200; status, _ = f.metrics() {
		if time.Now().After(deadline) {
			t.Fatal("veritabanı döndü, metrics dönmedi")
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.expectMetrics(counted) // kesinti Claude sayacını sıfırlamaz
}

// Son sorgu patlasa da ilk sorguların sayıları 200 ile gitmez.
func TestMetricsAreAllOrNothing(t *testing.T) {
	f, _ := setup(t)
	f.exec("ALTER TABLE channels RENAME paused_until TO eski")
	if status, body := f.metrics(); status != 503 || strings.Contains(body, "composer_") {
		t.Fatalf("%d:\n%s", status, body)
	}
}

// Numara, ad veya hata metni etikete girseydi her mesaj ayrı satır açardı.
func TestMetricLabels(t *testing.T) {
	f, _ := setup(t)
	f.attempt(f.message("sms", "failed"), 1, "rejected", 400, "1 second")
	_, body := f.metrics()
	line := regexp.MustCompile(`^composer_[a-z_]+\{(channel="(sms|email)"(,(status="[a-z_]+"|code="(\d{3}|none)"))?|status="[a-z]+")\} [0-9.]+$`)
	for text := range strings.Lines(body) {
		if text = strings.TrimSuffix(text, "\n"); !strings.HasPrefix(text, "# ") && !line.MatchString(text) {
			t.Errorf("beklenmeyen satır: %s", text)
		}
	}
}
