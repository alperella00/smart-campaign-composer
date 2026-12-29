// Package eval, hazır brief'leri uygulamanın kendi HTTP adreslerinden geçirir ve cevapları
// okunacak bir rapora yazar (Karar 11). Puan vermez; doğruyu yanlışı okuyan kişi işaretler.
package eval

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/api"
	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/llm"
)

//go:embed briefler.json
var briefs []byte

// Case, sorulacak brief ve onun doğru cevabıdır. Group "bilinen" ise cevabı Claude'a
// verilen talimatta geçer, "yeni" ise geçmez.
type Case struct {
	No       int    `json:"no"`
	Group    string `json:"group"`
	Brief    string `json:"brief"`
	Expected string `json:"expected"`
}

func Cases() (cases []Case, err error) {
	err = json.Unmarshal(briefs, &cases)
	return cases, err
}

// result, bir brief'in başına gelenlerdir: kural, soru veya hata.
type result struct {
	Case
	Rule     json.RawMessage
	Reach    audience.Reach
	Question string
	Problem  string
	Took     time.Duration
	Texts    []text // kural çıktıysa SMS ve email
}

type text struct {
	Channel, Subject, Body string
	Problem                string          // doluysa metin kaydedilmedi
	Warnings               []string        // ekranda pazarlamacıya da görünürdü
	Parts                  []time.Duration // her parçanın ekrana ulaştığı an
}

// Write brief'leri sırayla sorar ve dir'e raporu yazar. Claude'la konuşulduysa ham istek ve
// cevaplar da aynı adlı .jsonl dosyasındadır. Var olan dosyanın üstüne yazmaz: içinde
// okuyanın işaretleri olabilir. İş yarıda kalırsa o ana kadarki cevaplar yine yazılır.
func Write(ctx context.Context, db *pgxpool.Pool, model llm.Model, recorder *Recorder, cases []Case, dir string, now time.Time) (failed error) {
	name := filepath.Join(dir, now.Format("2006-01-02-1504-")+model.Name())
	// Dosyalar ilk istekten önce açılır; yazılamayacak bir rapor için token harcanmaz.
	report, err := create(name + ".md")
	if err != nil {
		return err
	}
	files := []*os.File{report}
	if model.Name() != campaign.SourceMock {
		raw, err := create(name + ".jsonl")
		if err != nil {
			return errors.Join(err, report.Close(), os.Remove(report.Name()))
		}
		files, recorder.out = append(files, raw), raw
	}

	results, failed := run(ctx, api.New(ctx, db, model).Handler(), cases, recorder)
	if len(results) > 0 {
		_, err := report.WriteString(render(model.Name(), now, len(cases), results, recorder.calls))
		failed = errors.Join(failed, err)
	}
	for _, f := range files {
		failed = errors.Join(failed, f.Close())
		if len(results) == 0 {
			failed = errors.Join(failed, os.Remove(f.Name()))
		}
	}
	return failed
}

func create(name string) (*os.File, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
}

// run brief'leri tek tek sorar: aynı anda sorulsa süreler karışır, Claude'un dakikalık
// istek sınırına takılırdı.
func run(ctx context.Context, app http.Handler, cases []Case, recorder *Recorder) ([]result, error) {
	var results []result
	for i, c := range cases {
		recorder.brief = c.No
		r, err := ask(ctx, app, c, recorder)
		if err := errors.Join(err, ctx.Err(), recorder.err); err != nil {
			return results, err
		}
		results = append(results, r)
		// Loga brief ve metin yazılmaz, yalnızca kaçıncıda olunduğu düşer.
		slog.Info("brief soruldu", "sıra", fmt.Sprintf("%d/%d", i+1, len(cases)))
	}
	return results, nil
}

// reply, API'nin üç cevabının birleşimidir: yeni kampanya, kaydedilen metin ve ret.
type reply struct {
	ID       int64           `json:"id"`
	Version  int             `json:"version"`
	Rule     json.RawMessage `json:"rule"`
	Reach    audience.Reach  `json:"reach"`
	SMSBody  string          `json:"sms_body"`
	Subject  string          `json:"email_subject"`
	Body     string          `json:"email_body"`
	Warnings []string        `json:"warnings"`
	campaign.Rejection
}

func ask(ctx context.Context, app http.Handler, c Case, recorder *Recorder) (result, error) {
	r := result{Case: c}
	recorder.step = "kitle"
	created, page, err := post(ctx, app, "/api/campaigns", map[string]any{"brief": c.Brief})
	r.Took = page.took
	switch {
	case err != nil:
		return r, err
	case created.Code == campaign.NeedsClarification:
		r.Question = created.Message
		return r, nil
	case created.Code != "":
		r.Problem = problem(created)
		return r, nil
	}
	r.Rule, r.Reach = created.Rule, created.Reach

	version := created.Version
	for _, channel := range []string{"sms", "email"} {
		recorder.step = channel
		written, page, err := post(ctx, app, fmt.Sprintf("/api/campaigns/%d/generate", created.ID),
			map[string]any{"version": version, "channel": channel})
		if err != nil {
			return r, err
		}
		t := text{Channel: channel, Parts: page.parts}
		if written.Code != "" {
			t.Problem = problem(written)
		} else {
			version = written.Version
			t.Body, t.Warnings = written.SMSBody, written.Warnings
			if channel == "email" {
				t.Subject, t.Body = written.Subject, written.Body
			}
		}
		r.Texts = append(r.Texts, t)
	}
	return r, nil
}

func problem(r reply) string {
	return strings.Join(append([]string{r.Message}, r.Problems...), "; ")
}

// post isteği uygulamanın kendi yönlendiricisine verir, ağ araya girmez.
func post(ctx context.Context, app http.Handler, path string, body any) (reply, *page, error) {
	p := &page{header: http.Header{}, start: time.Now()}
	raw, err := json.Marshal(body)
	if err != nil {
		return reply{}, p, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(raw))
	if err != nil {
		return reply{}, p, err
	}
	app.ServeHTTP(p, request)
	p.took = time.Since(p.start)

	// Akan cevapta sonucu son olay ("done" veya "error") söyler.
	last := p.body
	if strings.HasPrefix(p.header.Get("Content-Type"), "text/event-stream") {
		_, last, _ = bytes.Cut(p.last, []byte("\ndata: "))
	}
	var got reply
	if err := json.Unmarshal(last, &got); err != nil {
		return got, p, fmt.Errorf("API'nin cevabı okunamadı: %w", err)
	}
	if got.Code == "llm_unauthorized" { // bütün brief'ler aynı hatayı alırdı
		return got, p, errors.New(got.Message)
	}
	return got, p, nil
}

// page tarayıcının yerine geçer: gelen cevabı ve parçaların ne zaman geldiğini tutar.
type page struct {
	header http.Header
	start  time.Time
	took   time.Duration
	body   []byte
	last   []byte // son yazılan olay; uygulama her olayı tek seferde yazar
	parts  []time.Duration
}

func (p *page) Header() http.Header { return p.header }
func (p *page) WriteHeader(int)     {}
func (p *page) Flush()              {}

func (p *page) Write(b []byte) (int, error) {
	p.body, p.last = append(p.body, b...), bytes.Clone(b)
	switch {
	case bytes.HasPrefix(b, []byte("event: text\n")):
		p.parts = append(p.parts, time.Since(p.start))
	case bytes.HasPrefix(b, []byte("event: restart\n")):
		p.parts = nil // ekrandaki metin silinir, baştan yazılır
	}
	return len(b), nil
}
