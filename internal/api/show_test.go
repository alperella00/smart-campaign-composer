package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// fetch cevabı alanlarıyla döner; reply'da karşılığı olmayan alan da görünür.
func (f fixture) fetch(method, path, body string) (int, map[string]any) {
	f.t.Helper()
	req, err := http.NewRequestWithContext(f.t.Context(), method, f.url+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	got := map[string]any{}
	if err := json.Unmarshal(raw, &got); err != nil {
		f.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		f.t.Errorf("%s %s cevabı saklanabilir", method, path)
	}
	return res.StatusCode, got
}

func (f fixture) show(id int64) map[string]any {
	f.t.Helper()
	status, got := f.fetch("GET", fmt.Sprintf("/api/campaigns/%d", id), "")
	if status != 200 {
		f.t.Fatalf("%d: %v", status, got)
	}
	return got
}

// counts, bir kanalın durum sayılarıdır.
func counts(view map[string]any, channel string) map[string]any {
	return view["messages"].(map[string]any)[channel].(map[string]any)
}

func total(view map[string]any, channel string) (sum int) {
	for _, n := range counts(view, channel) {
		sum += int(n.(float64))
	}
	return sum
}

// Sayfa yenilenince ekran, son işlemin cevabında gördüğünü eksiksiz geri alır.
func TestShowReturnsWhatTheLastReplySaid(t *testing.T) {
	f, _ := setup(t)
	same := func(step string, reply map[string]any) map[string]any {
		t.Helper()
		view := f.show(int64(reply["id"].(float64)))
		for field, want := range reply {
			if got, ok := view[field]; !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %s = %v, cevapta %v", step, field, got, want)
			}
		}
		return view
	}
	_, created := f.fetch("POST", "/api/campaigns", `{"brief":"İzmir'deki müşterilere %30 indirim"}`)
	view := same("brief", created)
	if view["reach"].(map[string]any)["sms"] != 2.0 || view["rule_source"] != "mock" || view["notice"] == "" ||
		view["generating"] != false || view["status"] != "draft" || total(view, "sms")+total(view, "email") != 0 {
		t.Fatalf("yeni taslak: %v", view)
	}
	id := int64(created["id"].(float64))
	path := fmt.Sprintf("/api/campaigns/%d", id)
	_, edited := f.fetch("PATCH", path, `{"version":1,"send_email":false,"sms_body":"%50 indirim {{kupon}}"}`)
	view = same("düzenleme", edited)
	if len(view["problems"].([]any)) != 1 || len(view["warnings"].([]any)) != 1 || view["sms_source"] != "human" || view["reach"] == nil {
		t.Fatalf("hatalı taslak: %v", view)
	}

	g := f.start(id, 2)
	if view := f.show(id); view["generating"] != true || view["version"] != 2.0 {
		t.Fatalf("üretim sürerken: %v", view)
	}
	if err := g.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	if view := f.show(id); view["generating"] != false {
		t.Fatalf("üretim bitince: %v", view)
	}
	for _, path := range []string{fmt.Sprintf("/api/campaigns/%d", id+1000), "/api/campaigns/abc"} {
		if status, got := f.fetch("GET", path, ""); status != 404 || got["code"] != "not_found" {
			t.Errorf("%s: %d %v", path, status, got)
		}
	}
}

// Her durumdan farklı sayıda mesaj vardır; toplam, onayın bildirdiği sayıdır.
func TestShowCountsOnlyItsOwnMessages(t *testing.T) {
	f, _ := setup(t)
	f.exec(`INSERT INTO users (email, phone, city, sms_consent, email_consent)
		SELECT n || '@example.com', '+90 0' || n, 'İzmir', true, n <= 3 FROM generate_series(1, 26) AS n`)
	id, other := f.draft(inIzmir), f.draft(inIzmir)
	approved := f.approve(id, `{"version":1}`)
	if got := f.approve(other, `{"version":1}`); approved.SMS != 28 || approved.Email != 5 || got.SMS != 28 {
		t.Fatalf("onay: %+v, diğeri %+v", approved, got)
	}
	// 1 queued, 2 retry_wait, 3 sending, ... 7 skipped; email'ler kuyrukta kalır.
	f.exec(`UPDATE messages m SET status = s.status, first_claimed_at = CASE WHEN s.status <> 'queued' THEN now() END,
			finish_reason = CASE s.status WHEN 'sent' THEN 'accepted' WHEN 'failed' THEN 'rejected'
				WHEN 'unknown' THEN 'expired' WHEN 'skipped' THEN 'consent_withdrawn' END
		FROM (SELECT status, row_number() OVER (ORDER BY i) AS n
			FROM unnest('{queued,retry_wait,sending,sent,failed,unknown,skipped}'::text[]) WITH ORDINALITY AS x (status, i),
				generate_series(1, i)) AS s
		WHERE m.campaign_id = $1 AND m.channel = 'sms'
			AND s.n = (SELECT count(*) FROM messages b WHERE b.campaign_id = $1 AND b.channel = 'sms' AND b.id <= m.id)`, id)
	view := f.show(id)
	want := map[string]any{"queued": 1.0, "retry_wait": 2.0, "sending": 3.0, "sent": 4.0, "failed": 5.0, "unknown": 6.0, "skipped": 7.0}
	if !reflect.DeepEqual(counts(view, "sms"), want) || total(view, "sms") != approved.SMS {
		t.Errorf("SMS: %v", counts(view, "sms"))
	}
	if counts(view, "email")["queued"] != 5.0 || total(view, "email") != approved.Email {
		t.Errorf("email: %v", counts(view, "email"))
	}
	if view["status"] != "sending" || view["reach"] != nil || view["approved_at"] == nil {
		t.Errorf("onaylı kampanya: %v", view)
	}
}

// Kampanya, ekranın sorguları arasında biter. Kilit, sorguyu tam o anda bekletir; hangi
// tablonun önce okunduğu bilinmesin diye ikisi de denenir.
func TestShowReadsOneMoment(t *testing.T) {
	for _, table := range []string{"campaigns", "messages"} {
		t.Run(table, func(t *testing.T) {
			f, _ := setup(t)
			id := f.draft(inIzmir)
			f.approve(id, `{"version":1}`)
			tx, err := f.db.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			for _, sql := range []string{
				"LOCK TABLE " + table + " IN ACCESS EXCLUSIVE MODE",
				"UPDATE messages SET status = 'sent', first_claimed_at = now(), finish_reason = 'accepted'",
				"UPDATE campaigns SET status = 'completed', completed_at = now()",
			} {
				if _, err := tx.Exec(t.Context(), sql); err != nil {
					t.Fatal(err)
				}
			}
			during := make(chan map[string]any, 1)
			go func() {
				defer close(during) // istek başarısız olursa test beklemede kalmaz
				during <- f.show(id)
			}()
			f.waitBlocked()
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			for step, view := range map[string]map[string]any{"biterken": <-during, "bittikten sonra": f.show(id)} {
				if view == nil {
					continue // hatayı show yazdı
				}
				waiting := counts(view, "sms")["queued"].(float64) + counts(view, "email")["queued"].(float64)
				sent := counts(view, "sms")["sent"].(float64) + counts(view, "email")["sent"].(float64)
				if (view["status"] == "completed") != (waiting == 0) || waiting+sent != 4 {
					t.Errorf("%s: durum %v, %v bekleyen, %v gönderilmiş", step, view["status"], waiting, sent)
				}
			}
		})
	}
}

// Süresi dolmuş duraklama tabloda kalır, ama kanal artık durmuyordur.
func TestShowTellsWhichChannelIsPaused(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	f.approve(id, `{"version":1}`)
	if view := f.show(id); !reflect.DeepEqual(view["paused"], map[string]any{}) {
		t.Errorf("hiçbir kanal durmuyorken: %v", view["paused"])
	}
	f.exec(`UPDATE channels SET pause_reason = name || ' durdu',
		paused_until = CASE name WHEN 'sms' THEN timestamptz '2100-01-01T00:00:00Z' ELSE now() - interval '1 second' END`)
	want := map[string]any{"sms": map[string]any{"until": "2100-01-01T00:00:00Z", "reason": "sms durdu"}}
	if view := f.show(id); !reflect.DeepEqual(view["paused"], want) {
		t.Errorf("SMS dururken: %v", view["paused"])
	}
}
