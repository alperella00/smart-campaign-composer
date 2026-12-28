package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/claudetest"
	"smart-campaign-composer/internal/llm"
)

const (
	secretKey = "sk-ant-gizli"
	okIzmir   = `{"status":"ok","question":null,"audience":"filtered","conditions":[{"type":"City","op":"In","values":["izmir"]}]}`
	cart7     = `{"status":"ok","question":null,"audience":"filtered","conditions":[{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":7}]}`
)

// answer, sahte Claude'un cevabıdır: status 200 ise stop ve text, değilse hata. Akan
// cevapta stop boşsa bağlantı metinden sonra kopar.
type answer struct {
	status int
	stop   string
	text   string
}

func says(text string) answer { return answer{200, "end_turn", text} }

// fakeClaude, cevapları sırayla verir (sonuncusu tekrar eder) ve istekleri sayar. hold
// doluysa cevap vermeden önce onun kapanmasını bekler.
type fakeClaude struct {
	calls     atomic.Int32
	cancelled atomic.Int32
	started   chan struct{}
	hold      chan struct{}
	// holdAfterText: akan metin yazılır, bitmeden önce bunun kapanması beklenir.
	holdAfterText chan struct{}
	last          atomic.Value
	model         llm.Model
}

func (f *fakeClaude) lastBody() string { return f.last.Load().(string) }

func claude(t *testing.T, answers ...answer) *fakeClaude {
	t.Helper()
	f := &fakeClaude{started: make(chan struct{}, 100)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.last.Store(string(body))
		a := answers[min(int(f.calls.Add(1)), len(answers))-1]
		f.started <- struct{}{}
		if f.hold != nil {
			select {
			case <-f.hold:
			case <-r.Context().Done():
				f.cancelled.Add(1)
				return
			}
		}
		if a.status == 200 && strings.Contains(string(body), `"stream":true`) {
			if f.holdAfterText != nil {
				claudetest.Stream(&holdEnd{w, f.holdAfterText}, a.stop, a.text, 3)
				return
			}
			claudetest.Stream(w, a.stop, a.text, 3)
			if a.stop == "" {
				panic(http.ErrAbortHandler)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if a.status != 200 {
			w.WriteHeader(a.status)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"api_error","message":"olmadı"}}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":%q,
			"content":[{"type":"text","text":%q}],"usage":{"input_tokens":1,"output_tokens":1}}`, a.stop, a.text)
	}))
	t.Cleanup(server.Close)
	f.model = llm.New(secretKey, "claude-haiku-5-5", llm.Limits{Request: 5 * time.Second, Total: 10 * time.Second,
		Retry: backoff.Policy{Base: time.Millisecond, Max: 2 * time.Millisecond}}, option.WithBaseURL(server.URL))
	return f
}

// holdEnd, mesajın kapanış olayını bekletir.
type holdEnd struct {
	http.ResponseWriter
	until chan struct{}
}

func (h *holdEnd) Unwrap() http.ResponseWriter { return h.ResponseWriter }

func (h *holdEnd) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("message_delta")) {
		<-h.until
	}
	return h.ResponseWriter.Write(b)
}

// with, aynı veritabanını başka bir LLM ile sunar.
func (f fixture) with(change func(*api.Server)) fixture {
	f.url = serve(f.t, f.db, change)
	return f
}

func (f fixture) withClaude(c *fakeClaude) fixture {
	return f.with(func(s *api.Server) { s.LLM = c.model })
}

func (f fixture) create(brief string) reply {
	f.t.Helper()
	return f.send(f.t.Context(), "POST", "/api/campaigns", map[string]any{"brief": brief})
}

func (f fixture) changeBrief(id int64, version int, brief string) reply {
	f.t.Helper()
	return f.send(f.t.Context(), "PUT", fmt.Sprintf("/api/campaigns/%d/brief", id), map[string]any{"version": version, "brief": brief})
}

func (f fixture) send(ctx context.Context, method, path string, body any) reply {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	got, err := call(ctx, method, f.url+path, string(raw))
	if err != nil {
		f.t.Error(err)
	}
	return got
}

// content, pazarlamacının gördüğü alanlardır; üretim numarası gibi iç alanlar girmez.
func (f fixture) content(id int64) string {
	f.t.Helper()
	var row string
	if err := f.db.QueryRow(f.t.Context(), `SELECT (to_jsonb(c) - 'generation_no')::text FROM campaigns c WHERE id = $1`, id).Scan(&row); err != nil {
		f.t.Fatal(err)
	}
	return row
}

func (f fixture) campaigns() (n int) {
	f.t.Helper()
	if err := f.db.QueryRow(f.t.Context(), "SELECT count(*) FROM campaigns").Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// waitUnlocked, isteği kesilen üretimin kilidinin açılmasını bekler. Kendi süresi 2 dakikadır.
func (f fixture) waitUnlocked(id int64) {
	f.t.Helper()
	for range 300 {
		var open bool
		if err := f.db.QueryRow(f.t.Context(), "SELECT generating_until IS NULL FROM campaigns WHERE id = $1", id).Scan(&open); err != nil {
			f.t.Fatal(err)
		}
		if open {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("üretim kilidi açılmadı")
}

// Key olmadan: brief'ten kampanya, elle metin, onay. Her adım öncekinin sürümüyle geçer.
func TestBriefToApprovalWithoutKey(t *testing.T) {
	f, _ := setup(t)
	c := f.create("İzmir'deki müşterilere %30 indirim")
	if c.status != 200 || c.ID == 0 || c.Version != 1 || c.RuleSource != "mock" || c.Notice != campaign.MockNotice {
		t.Fatalf("yeni kampanya: %+v", c)
	}
	if c.Reach.Matched != 4 || c.Reach.SMS != 2 || c.Reach.Email != 2 || c.Reach.Everyone {
		t.Fatalf("kitle: %+v", c.Reach)
	}
	var brief string
	var same bool
	if err := f.db.QueryRow(t.Context(), "SELECT brief, rule = $2::jsonb AND rule = $3::jsonb FROM campaigns WHERE id = $1", c.ID, inIzmir, string(c.Rule)).Scan(&brief, &same); err != nil || !same || brief != "İzmir'deki müşterilere %30 indirim" {
		t.Fatalf("kayıtlı brief %q, cevaptaki kural %s (%v)", brief, c.Rule, err)
	}
	if got := f.approve(c.ID, `{"version":1}`); got.status != 422 {
		t.Fatalf("metinsiz onay: %+v", got)
	}
	// Claude hiç metin yazamasa da pazarlamacı kendisi yazıp devam eder.
	if got := f.withClaude(claude(t, answer{401, "", ""})).generate(t.Context(), c.ID, write(1, "sms")); got.Code != "llm_unauthorized" {
		t.Fatalf("yanlış key: %+v", got)
	}
	e := f.edit(c.ID, `{"version":1,"sms_body":"%30 indirim","email_subject":"Konu","email_body":"%30 indirim"}`)
	if e.status != 200 || len(e.Problems) != 0 {
		t.Fatalf("metin: %+v", e)
	}
	c = f.changeBrief(c.ID, e.Version, "herkese %40 indirim")
	if c.status != 200 || c.Version != 3 || !c.Reach.Everyone || c.Reach.Matched != 5 || len(c.Problems) == 0 {
		t.Fatalf("brief değiştirme: %+v", c)
	}
	e = f.edit(c.ID, `{"version":3,"sms_body":"%40 indirim","send_email":false}`)
	if got := f.approve(c.ID, fmt.Sprintf(`{"version":%d,"confirm_all":true}`, e.Version)); got.status != 200 || got.SMS != 3 || got.Email != 0 {
		t.Fatalf("onay: %+v", got)
	}
	if got := f.changeBrief(c.ID, e.Version, "herkese"); got.status != 409 || got.Code != "already_approved" {
		t.Fatalf("onaydan sonra brief: %+v", got)
	}
}

// Kural çıkmayan her durumda yeni kampanya açılmaz, var olan kampanya olduğu gibi kalır.
func TestFailedBriefSavesNothing(t *testing.T) {
	f, _ := setup(t)
	for name, c := range map[string]struct {
		answers  []answer
		status   int
		code     string
		says     string // pazarlamacının göreceği
		requests int32
	}{
		"ret":              {[]answer{{200, "refusal", okIzmir}}, 422, "llm_refused", "Brief'i değiştirip", 1},
		"token sınırı":     {[]answer{{200, "max_tokens", okIzmir}}, 502, "llm_cut_off", "tekrar deneyin", 1},
		"tanınmayan bitiş": {[]answer{{200, "yeni_neden", okIzmir}}, 502, "llm_unexpected", "tekrar deneyin", 1},
		"geçersiz kural":   {[]answer{says(`{"status":"ok"}`)}, 422, "llm_invalid", "netleştirip", 2},
		"belirsiz istek":   {[]answer{says(strings.Replace(okIzmir, `"ok","question":null`, `"needs_clarification","question":"Hangi süre?"`, 1))}, 422, "needs_clarification", "Hangi süre?", 1},
		"desteklenmeyen":   {[]answer{says(strings.Replace(okIzmir, `"ok","question":null`, `"unsupported","question":"Tutar yok"`, 1))}, 422, "needs_clarification", "Tutar yok", 1},
		"yanlış key":       {[]answer{{401, "", ""}}, 502, "llm_unauthorized", "ANTHROPIC_API_KEY", 1},
		"yoğunluk":         {[]answer{{529, "", ""}}, 503, "llm_unavailable", "yoğun", 3},
	} {
		t.Run(name, func(t *testing.T) {
			f := f
			f.t = t
			var log bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			defer slog.SetDefault(old)

			id := f.draft(cart30)
			before, count := f.content(id), f.campaigns()
			for kind, try := range map[string]func(fixture) reply{
				"yeni":    func(f fixture) reply { return f.create("Son 7 günde sepetine ekleyenler") },
				"değişen": func(f fixture) reply { return f.changeBrief(id, 1, "Son 7 günde sepetine ekleyenler") },
			} {
				fake := claude(t, c.answers...)
				got := try(f.withClaude(fake))
				if got.status != c.status || got.Code != c.code || !strings.Contains(got.Error, c.says) || got.Notice != "" {
					t.Errorf("%s: %+v", kind, got)
				}
				if n := fake.calls.Load(); n != c.requests {
					t.Errorf("%s: %d istek gitti, beklenen %d", kind, n, c.requests)
				}
				if strings.Contains(got.Error, secretKey) {
					t.Errorf("%s: key cevapta", kind)
				}
			}
			if after := f.content(id); after != before || f.campaigns() != count {
				t.Errorf("başarısız brief iz bıraktı\nönce  %s\nsonra %s", before, after)
			}
			if strings.Contains(log.String(), secretKey) {
				t.Errorf("key logda: %s", log.String())
			}
			// Kilit açık, sürüm aynı: pazarlamacı yenilemeden devam eder.
			if got := f.edit(id, `{"version":1,"sms_body":"Elle"}`); got.status != 200 {
				t.Errorf("sonraki düzenleme: %+v", got)
			}
		})
	}
}

// Kural aynı kalsa da eski metin gider: yeni brief'teki oranı söylemez.
func TestNewBriefClearsTexts(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	got := f.withClaude(claude(t, says(okIzmir))).changeBrief(id, 1, "İzmir'dekilere %40")
	if got.status != 200 || got.Version != 2 || got.RuleSource != "claude-haiku-5-5" || got.Notice != "" {
		t.Fatalf("brief değiştirme: %+v", got)
	}
	var clean bool
	if err := f.db.QueryRow(t.Context(), `SELECT rule = $2::jsonb AND sms_body || email_subject || email_body = ''
		AND brief = 'İzmir''dekilere %40' AND generating_until IS NULL FROM campaigns WHERE id = $1`, id, inIzmir).Scan(&clean); err != nil || !clean {
		t.Fatalf("kayıt: %s (%v)", f.row(id), err)
	}
	if got := f.approve(id, `{"version":2}`); got.status != 422 {
		t.Fatalf("eski metinle onay: %+v", got)
	}
}

// Bu istekler Claude'a hiç gitmez ve kilit almaz.
func TestBriefRejectedBeforeClaude(t *testing.T) {
	f, _ := setup(t)
	fake := claude(t, says(okIzmir))
	f = f.withClaude(fake)
	id := f.draft(inIzmir)
	f.edit(id, `{"version":1,"sms_body":"Diğer sekmede elle yazıldı"}`)
	before, count := f.row(id), f.campaigns()

	for brief, says := range map[string]string{
		"":                        "boş",
		" \n":                     "boş",
		strings.Repeat("ş", 2001): "2001",
		"İzmir\x00":               "geçersiz karakter",
	} {
		if got := f.create(brief); got.status != 422 || got.Code != "bad_input" || !strings.Contains(got.Error, says) {
			t.Errorf("yeni, %d byte: %+v", len(brief), got)
		}
		if got := f.changeBrief(id, 2, brief); got.status != 422 || got.Code != "bad_input" {
			t.Errorf("değişen, %d byte: %+v", len(brief), got)
		}
	}
	if got := f.changeBrief(id, 1, "İzmir'dekiler"); got.status != 409 || got.Code != "stale_version" {
		t.Errorf("eski sürüm: %+v", got)
	}
	if got := f.changeBrief(id+1000, 1, "İzmir'dekiler"); got.status != 404 {
		t.Errorf("olmayan kampanya: %+v", got)
	}
	if n := fake.calls.Load(); n != 0 || f.row(id) != before || f.campaigns() != count {
		t.Fatalf("%d istek gitti, satır %s", n, f.row(id))
	}
	if got := f.create(strings.Repeat("ş", 2000)); got.status != 200 || fake.calls.Load() != 1 {
		t.Fatalf("2.000 harf: %+v", got)
	}
}

// Claude çalışırken gelen güncel sürümlü istekler "üretiliyor" cevabı alır.
func TestBusyWhileClaudeWorks(t *testing.T) {
	f, _ := setup(t)
	fake := claude(t, says(cart7))
	fake.hold = make(chan struct{})
	f = f.withClaude(fake)
	id := f.draft(cart30)

	var wg sync.WaitGroup
	var first reply
	wg.Go(func() { first = f.changeBrief(id, 1, "Son 7 günde sepetine ekleyenler") })
	<-fake.started
	for name, got := range map[string]reply{
		"brief":     f.changeBrief(id, 1, "İzmir'dekiler"),
		"düzenleme": f.edit(id, `{"version":1,"sms_body":"Elle"}`),
		"onay":      f.approve(id, `{"version":1}`),
		"metin":     f.generate(t.Context(), id, write(1, "sms")).reply,
	} {
		if got.status != 409 || got.Code != "generating" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	close(fake.hold)
	wg.Wait()
	if first.status != 200 || first.Version != 2 || first.Reach.Matched != 2 || fake.calls.Load() != 1 {
		t.Fatalf("ilk istek: %+v, %d istek", first, fake.calls.Load())
	}
}

// Tarayıcı kapanınca veya api kapanırken Claude isteği kesilir ve kilit hemen açılır.
func TestInterruptedWorkUnlocks(t *testing.T) {
	f, _ := setup(t)
	type stop func(closeBrowser, stopAPI func())
	browserCloses := func(closeBrowser, _ func()) { closeBrowser() }
	apiStops := func(_, stopAPI func()) { stopAPI() }
	brief := func(ctx context.Context, f fixture, id int64) reply {
		got, _ := call(ctx, "PUT", fmt.Sprintf("%s/api/campaigns/%d/brief", f.url, id), `{"version":1,"brief":"Son 7 gün"}`)
		return got
	}
	text := func(ctx context.Context, f fixture, id int64) reply {
		return f.generate(ctx, id, write(1, "sms")).reply
	}
	for name, c := range map[string]struct {
		interrupt stop
		send      func(context.Context, fixture, int64) reply
		status    int // api kapanırken
	}{
		"brief, tarayıcı kapandı": {browserCloses, brief, 0},
		"brief, api kapanıyor":    {apiStops, brief, 503},
		"metin, tarayıcı kapandı": {browserCloses, text, 0},
		"metin, api kapanıyor":    {apiStops, text, 200}, // akış başlamıştı, hata olay olarak gelir
	} {
		t.Run(name, func(t *testing.T) {
			f := f
			f.t = t
			fake := claude(t, says(cart7))
			fake.hold = make(chan struct{})
			running, stopAPI := context.WithCancel(t.Context())
			defer stopAPI()
			f = f.with(func(s *api.Server) { s.LLM, s.Running = fake.model, running })
			id := f.draft(cart30)
			before := f.content(id)

			browser, closeBrowser := context.WithCancel(t.Context())
			defer closeBrowser()
			var wg sync.WaitGroup
			var got reply
			wg.Go(func() {
				got = c.send(browser, f, id)
			})
			<-fake.started
			c.interrupt(closeBrowser, stopAPI)
			wg.Wait()
			if running.Err() != nil && (got.status != c.status || got.Code != "cancelled") {
				t.Fatalf("kapanırken cevap: %+v", got)
			}
			f.waitUnlocked(id)
			if after := f.content(id); after != before {
				t.Fatalf("yarıda kesilen istek satırı değiştirdi\nönce  %s\nsonra %s", before, after)
			}
			for i := 0; fake.cancelled.Load() == 0; i++ {
				if i == 300 {
					t.Fatal("Claude isteği iptal edilmedi")
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

// Diğer adreslerin süresi Claude'u bekleyen isteği kesmez, kendi süresi keser.
func TestClaudeRequestsHaveTheirOwnTimeout(t *testing.T) {
	f, _ := setup(t)
	fake := claude(t, says(okIzmir))
	fake.hold = make(chan struct{})
	id := f.draft(inIzmir)
	f = f.with(func(s *api.Server) { s.LLM, s.Timeout = fake.model, 100*time.Millisecond })
	time.AfterFunc(400*time.Millisecond, func() { close(fake.hold) })
	if got := f.changeBrief(id, 1, "İzmir'dekiler"); got.status != 200 {
		t.Fatalf("uzun süren sağlıklı istek: %+v", got)
	}
	writer := claude(t, sms("Metin"))
	writer.hold = make(chan struct{})
	time.AfterFunc(400*time.Millisecond, func() { close(writer.hold) })
	other := f.draft(inIzmir)
	if got := f.with(func(s *api.Server) { s.LLM, s.Timeout = writer.model, 100*time.Millisecond }).generate(t.Context(), other, write(1, "sms")); got.last() != "done" {
		t.Fatalf("uzun süren sağlıklı metin: %+v", got)
	}

	fake = claude(t, says(okIzmir))
	fake.hold = make(chan struct{}) // hiç cevap vermez
	f = f.with(func(s *api.Server) { s.LLM, s.GenerationTimeout = fake.model, 200*time.Millisecond })
	if got := f.changeBrief(id, 2, "İzmir'dekiler"); got.status != 503 {
		t.Fatalf("süresi dolan istek: %+v", got)
	}
	if got := f.edit(id, `{"version":2,"sms_body":"Elle"}`); got.status != 200 {
		t.Fatalf("süre dolunca kilit açılmadı: %+v", got)
	}
}

func TestEitherOrWarning(t *testing.T) {
	f, _ := setup(t)
	cities := strings.Replace(okIzmir, `"izmir"`, `"izmir","ankara"`, 1)
	for brief, c := range map[string]struct {
		rule string
		want int
	}{
		"İzmir'de olan VEYA sepetine ekleyen":   {okIzmir, 1},
		"İzmir'de olan ya da sepetine ekleyen":  {okIzmir, 1},
		"İzmir veya Ankara'dakiler":             {cities, 0},
		"İzmir'dekiler, yada demeden: Veyahut.": {okIzmir, 1},
		"İzmir'dekiler, Veyahut":                {okIzmir, 0},
	} {
		got := f.withClaude(claude(t, says(c.rule))).create(brief)
		if got.status != 200 || len(got.Warnings) != c.want {
			t.Errorf("%q: %d uyarı bekleniyordu: %+v", brief, c.want, got)
		}
		// Uyarı kampanyayla kalır, metin düzenlenince kaybolmaz.
		if e := f.edit(got.ID, `{"version":1,"sms_body":"Merhaba"}`); len(e.Warnings) != c.want {
			t.Errorf("%q düzenlemeden sonra: %+v", brief, e)
		}
	}
}
