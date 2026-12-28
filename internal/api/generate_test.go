package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/llm"
)

// generation, tarayıcının gördüğüdür: ya düz bir ret (reply) ya olaylar.
type generation struct {
	reply
	Events  []string          // sırayla olay adları, art arda gelen "text"ler birdir
	Preview map[string]string // son "restart"tan sonra akan metin
	SMSBody string            `json:"sms_body"`
	Subject string            `json:"email_subject"`
	Body    string            `json:"email_body"`
}

func (g generation) last() string {
	if len(g.Events) == 0 {
		return ""
	}
	return g.Events[len(g.Events)-1]
}

func (f fixture) generate(ctx context.Context, id int64, body map[string]any) generation {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("%s/api/campaigns/%d/generate", f.url, id), strings.NewReader(string(raw)))
	if err != nil {
		f.t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			f.t.Error(err)
		}
		return generation{}
	}
	defer func() { _ = res.Body.Close() }()
	got := generation{Preview: map[string]string{}}
	got.status = res.StatusCode
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
			f.t.Error(err)
		}
		return got
	}
	name := ""
	for lines := bufio.NewScanner(res.Body); lines.Scan(); {
		if after, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
			if name = after; got.last() != name {
				got.Events = append(got.Events, name)
			}
			continue
		}
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		var err error
		switch name {
		case "text":
			var piece struct{ Field, Text string }
			err = json.Unmarshal([]byte(data), &piece)
			got.Preview[piece.Field] += piece.Text
		case "restart":
			got.Preview = map[string]string{}
		default:
			err = json.Unmarshal([]byte(data), &got)
		}
		if err != nil {
			f.t.Errorf("%s olayı okunamadı: %v: %s", name, err, data)
		}
	}
	return got
}

func write(version int, channel string) map[string]any {
	return map[string]any{"version": version, "channel": channel}
}

func change(version int, channel, request string) map[string]any {
	return map[string]any{"version": version, "channel": channel, "request": request}
}

func sms(text string) answer {
	raw, _ := json.Marshal(map[string]string{"sms_body": text})
	return says(string(raw))
}

// Key olmadan bütün yol: brief, SMS, email, onay. Her adım öncekinin sürümüyle geçer.
func TestGenerateBothChannelsWithoutKey(t *testing.T) {
	f, _ := setup(t)
	c := f.create("İzmir'deki müşterilere %30 indirim")
	first := f.generate(t.Context(), c.ID, write(c.Version, "sms"))
	if strings.Join(first.Events, " ") != "text done" || first.Version != 2 || first.SMSSource != "mock" ||
		!strings.Contains(first.SMSBody, "%30") || first.Preview["sms_body"] != first.SMSBody || first.Body != "" {
		t.Fatalf("SMS: %+v", first)
	}
	second := f.generate(t.Context(), c.ID, write(first.Version, "email"))
	if second.last() != "done" || second.Version != 3 || second.SMSBody != first.SMSBody || second.Subject == "" ||
		second.Preview["email_subject"] != second.Subject || second.Preview["email_body"] != second.Body || len(second.Problems) != 0 {
		t.Fatalf("email: %+v", second)
	}
	// SMS'i yeniden üretmek email'i ve kitleyi değiştirmez.
	third := f.withClaude(claude(t, sms("Selam, %30 indirim"))).generate(t.Context(), c.ID, write(3, "sms"))
	if third.last() != "done" || third.SMSBody != "Selam, %30 indirim" || third.Subject != second.Subject || third.Body != second.Body ||
		string(third.Rule) != string(second.Rule) || third.SMSSource != "claude-haiku-5-5" {
		t.Fatalf("yeniden SMS: %+v", third)
	}
	if got := f.approve(c.ID, `{"version":4}`); got.status != 200 || got.SMS != 2 || got.Email != 2 {
		t.Fatalf("onay: %+v", got)
	}
	if got := f.generate(t.Context(), c.ID, write(4, "sms")); got.status != 409 || got.Code != "already_approved" {
		t.Fatalf("onaydan sonra üretim: %+v", got)
	}
}

// Başarısız üretimde kayıtlı metin ve sürüm durur; hata göründüğünde kilit açılmıştır.
func TestFailedGenerationKeepsTheText(t *testing.T) {
	f, _ := setup(t)
	for name, c := range map[string]struct {
		answers  []answer
		code     string
		says     string
		events   string
		requests int32
	}{
		"baştan ret":        {[]answer{{200, "refusal", ""}}, "llm_refused", "elle yazın", "error", 1},
		"akarken ret":       {[]answer{{200, "refusal", `{"sms_body":"Mer`}}, "llm_refused", "elle yazın", "text error", 1},
		"token sınırı":      {[]answer{{200, "max_tokens", `{"sms_body":"Mer`}}, "llm_cut_off", "yarıda", "text error", 1},
		"akarken kopar":     {[]answer{{200, "", `{"sms_body":"Mer`}}, "llm_interrupted", "yarıda", "text error", 1},
		"yanlış key":        {[]answer{{401, "", ""}}, "llm_unauthorized", "ANTHROPIC_API_KEY", "error", 1},
		"yoğunluk":          {[]answer{{529, "", ""}}, "llm_unavailable", "yoğun", "error", 3},
		"bozuk JSON":        {[]answer{says(`{"sms_body":"a"`)}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"161 harf":          {[]answer{sms(strings.Repeat("ş", 161))}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"uydurma oran":      {[]answer{sms("%50 indirim")}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"uydurma link":      {[]answer{sms("ornek.com")}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"bilinmeyen alan":   {[]answer{sms("{{coupon}}")}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"değişkene ek":      {[]answer{sms("{{first_name}}'e")}, "llm_invalid", "kontrolden", "text restart text error", 2},
		"elle yazılmış %40": {[]answer{sms("%40 indirim")}, "llm_invalid", "kontrolden", "text restart text error", 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := f
			f.t = t
			id := f.draft(inIzmir) // brief %30
			f.edit(id, `{"version":1,"sms_body":"Elle %40"}`)
			before := f.content(id)
			fake := claude(t, c.answers...)
			got := f.withClaude(fake).generate(t.Context(), id, write(2, "sms"))
			if got.status != 200 || strings.Join(got.Events, " ") != c.events || got.Code != c.code || !strings.Contains(got.Error, c.says) || got.Version != 0 {
				t.Errorf("olaylar: %+v", got)
			}
			if (len(got.Problems) > 0) != (c.code == "llm_invalid") {
				t.Errorf("metindeki hatalar: %q", got.Problems)
			}
			if n := fake.calls.Load(); n != c.requests {
				t.Errorf("%d istek gitti, beklenen %d", n, c.requests)
			}
			if after := f.content(id); after != before {
				t.Errorf("başarısız üretim iz bıraktı\nönce  %s\nsonra %s", before, after)
			}
			// SMS yazılamasa da email aynı sürümle denenebilir.
			if next := f.generate(t.Context(), id, write(2, "email")); next.last() != "done" || next.Version != 3 {
				t.Errorf("ardından email: %+v", next)
			}
		})
	}
}

// Bir kez yanlış yazıp düzelten Claude'un metni kaydedilir.
func TestCorrectedTextIsSaved(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	got := f.withClaude(claude(t, sms("%50 indirim"), sms("%30 indirim"))).generate(t.Context(), id, write(1, "sms"))
	if strings.Join(got.Events, " ") != "text restart text done" || got.SMSBody != "%30 indirim" || got.Preview["sms_body"] != got.SMSBody {
		t.Fatalf("düzeltme: %+v", got)
	}
}

// Talimattaki örnekler kendi kontrolümüzden düzeltmesiz geçer; yoksa Claude'a hatalı metni öğretiriz.
func TestExampleTextsPassTheCheck(t *testing.T) {
	f, _ := setup(t)
	params, err := llm.TextRequest("claude-haiku-5-5", llm.Job{Channel: "sms"})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	for line := range strings.Lines(params.System[0].Text) {
		channel := "sms"
		if strings.HasPrefix(line, `{"email_subject"`) {
			channel = "email"
		} else if !strings.HasPrefix(line, `{"sms_body"`) {
			continue
		}
		found[channel]++
		c := f.create("İzmir'dekilere yeni kahve çeşitlerimizi duyur")
		got := f.withClaude(claude(t, says(line))).generate(t.Context(), c.ID, write(c.Version, channel))
		if strings.Join(got.Events, " ") != "text done" || len(got.Warnings) != 0 {
			t.Errorf("%s örneği: %+v", channel, got)
		}
		// Talimatın Claude'dan istediği sınırlar, kontrolün sınırlarından dardır.
		if utf8.RuneCountInString(got.SMSBody) > 140 || utf8.RuneCountInString(got.Subject) > 60 {
			t.Errorf("%s örneği talimattaki sınırı aşıyor: %+v", channel, got)
		}
	}
	if found["sms"] != 1 || found["email"] != 1 {
		t.Fatalf("bulunan örnekler: %v", found)
	}
}

func TestChangeRequest(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir) // brief %30
	fake := claude(t, sms("%40 indirim: ornek.com"))
	got := f.withClaude(fake).generate(t.Context(), id, change(1, "sms", "%40 yap, ornek.com ekle"))
	if got.last() != "done" || got.Version != 2 || got.SMSBody != "%40 indirim: ornek.com" || got.Subject != "{{city}} için %30" || len(got.Warnings) != 3 {
		t.Fatalf("istekteki oran ve link: %+v", got) // uyarılar: oran, link, kanallarda farklı oran
	}
	body := fake.lastBody()
	for _, want := range []string{`\"request\":\"%40 yap, ornek.com ekle\"`, `\"current_text\":{\"sms_body\":\"Merhaba {{first_name}}, %30 indirim!\"}`, `\"brief\":\"%30 indirim hatırlat\"`} {
		if !strings.Contains(body, want) {
			t.Errorf("istekte %s yok: %s", want, body)
		}
	}

	if got = f.withClaude(claude(t, sms("Kısa: %40 ornek.com"))).generate(t.Context(), id, change(2, "sms", "kısalt")); got.last() != "done" || got.Version != 3 {
		t.Fatalf("kayıtlı metindeki oran: %+v", got)
	}
	before := f.content(id)
	if got = f.withClaude(claude(t, sms("%50"))).generate(t.Context(), id, change(3, "sms", "kısalt")); got.Code != "llm_invalid" || f.content(id) != before {
		t.Fatalf("Claude'un eklediği oran: %+v", got)
	}
	// Mock değiştirmiş gibi yapmaz.
	if got = f.generate(t.Context(), id, change(3, "sms", "kısalt")); got.Code != "llm_mock_limit" || !strings.Contains(got.Error, "ANTHROPIC_API_KEY") || f.content(id) != before {
		t.Fatalf("mock: %+v", got)
	}
}

// Bu istekler Claude'a gitmez; cevap akış değil, düz bir rettir.
func TestGenerationRejectedBeforeClaude(t *testing.T) {
	f, _ := setup(t)
	fake := claude(t, sms("Metin"))
	f = f.withClaude(fake)
	id, noRule, ready := f.draft(inIzmir), f.draft(""), f.draft(inIzmir)
	f.edit(id, `{"version":1,"sms_body":"","send_email":false}`)
	before := f.content(id)
	for name, c := range map[string]struct {
		id     int64
		body   map[string]any
		status int
		code   string
	}{
		"eski sürüm":          {id, write(1, "sms"), 409, "stale_version"},
		"olmayan kampanya":    {id + 1000, write(1, "sms"), 404, "not_found"},
		"bilinmeyen kanal":    {id, write(2, "push"), 422, "bad_input"},
		"kanal yok":           {id, map[string]any{"version": 2}, 422, "bad_input"},
		"seçilmemiş kanal":    {id, write(2, "email"), 422, "bad_input"},
		"kitlesiz kampanya":   {noRule, write(1, "sms"), 422, "not_ready"},
		"boş metinde istek":   {id, change(2, "sms", "kısalt"), 422, "bad_input"},
		"boş istek":           {ready, change(1, "sms", " "), 422, "bad_input"},
		"501 harflik istek":   {ready, change(1, "sms", strings.Repeat("ş", 501)), 422, "bad_input"},
		"tanınmayan istek":    {id, map[string]any{"version": 2, "chanel": "sms"}, 400, "bad_request"},
		"metin alanı eklemek": {id, map[string]any{"version": 2, "channel": "sms", "sms_body": "x"}, 400, "bad_request"},
	} {
		if got := f.generate(t.Context(), c.id, c.body); got.status != c.status || got.Code != c.code || len(got.Events) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if fake.calls.Load() != 0 || f.content(id) != before {
		t.Fatalf("%d istek gitti, satır %s", fake.calls.Load(), f.content(id))
	}
	if got := f.generate(t.Context(), id, write(2, "sms")); got.last() != "done" { // kilit takılı kalmadı
		t.Fatalf("ardından üretim: %+v", got)
	}
	if got := f.generate(t.Context(), ready, change(1, "sms", strings.Repeat("ş", 500))); got.last() != "done" {
		t.Fatalf("500 harflik istek: %+v", got)
	}
}

// Metin geldi ama kaydedilemedi: "done" değil "error" gelir, eski metin durur.
func TestDoneOnlyAfterSave(t *testing.T) {
	f, target := setup(t)
	for name, c := range map[string]struct {
		during func(f fixture, id int64, proxy *dbtest.Proxy)
		code   string
	}{
		"veritabanı koptu": {func(_ fixture, _ int64, proxy *dbtest.Proxy) { proxy.Stop() }, "internal"},
		"arada düzenlendi": {func(f fixture, id int64, _ *dbtest.Proxy) {
			f.exec("UPDATE campaigns SET generating_until = clock_timestamp() - interval '1 second' WHERE id = $1", id)
			if got := f.edit(id, `{"version":1,"sms_body":"Elle"}`); got.status != 200 {
				f.t.Errorf("düzenleme: %+v", got)
			}
		}, "stale_version"},
	} {
		t.Run(name, func(t *testing.T) {
			f := f
			f.t = t
			proxy := dbtest.NewProxy(t, target.Host)
			proxy.Start(t)
			throughProxy := *target
			throughProxy.Host = proxy.Addr
			fake := claude(t, sms("Claude'un metni"))
			fake.hold = make(chan struct{})
			dying := f
			dying.url = serve(t, dbtest.Pool(t, &throughProxy), func(s *api.Server) { s.LLM = fake.model })

			id := f.draft(inIzmir)
			done := make(chan generation)
			go func() { done <- dying.generate(t.Context(), id, write(1, "sms")) }()
			<-fake.started
			c.during(f, id, proxy)
			close(fake.hold)
			if got := <-done; got.last() != "error" || got.Code != c.code {
				t.Fatalf("olaylar: %+v", got)
			}
			if row := f.row(id); strings.Contains(row, "Claude'un metni") {
				t.Fatalf("metin kaydedildi: %s", row)
			}
		})
	}
}

// Metin yazıldıkça gelir: Claude daha bitirmeden tarayıcı ilk parçayı görmüştür.
func TestTextArrivesWhileWriting(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	fake := claude(t, sms("Merhaba, %30 indirim seni bekliyor"))
	fake.holdAfterText = make(chan struct{})
	release := sync.OnceFunc(func() { close(fake.holdAfterText) })
	t.Cleanup(release) // test düşerse sahte Claude beklemede kalmasın
	f = f.withClaude(fake)
	req, err := http.NewRequestWithContext(t.Context(), "POST", fmt.Sprintf("%s/api/campaigns/%d/generate", f.url, id), strings.NewReader(`{"version":1,"channel":"sms"}`))
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan string, 100)
	go func() {
		defer close(seen)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer func() { _ = res.Body.Close() }()
		for lines := bufio.NewScanner(res.Body); lines.Scan(); {
			seen <- lines.Text()
		}
	}()
	timeout := time.After(3 * time.Second)
	for text, released := false, false; ; {
		select {
		case line, open := <-seen:
			if !open {
				t.Fatal("done gelmedi")
			}
			if line == "event: text" && !released {
				text, released = true, true
				release()
			}
			if line == "event: done" {
				if !text {
					t.Fatal("metin parçası gelmeden bitti")
				}
				return
			}
		case <-timeout:
			t.Fatal("Claude bitirmeden metin görünmedi")
		}
	}
}
