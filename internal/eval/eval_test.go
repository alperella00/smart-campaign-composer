package eval_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/campaign"
	"smart-campaign-composer/internal/claudetest"
	"smart-campaign-composer/internal/dbtest"
	"smart-campaign-composer/internal/eval"
	"smart-campaign-composer/internal/llm"
	"smart-campaign-composer/internal/migrations"
	"smart-campaign-composer/internal/seed"
)

const (
	key     = "sk-ant-gizli"
	account = "hesap-kimligi"
	example = `{"status":"ok","question":null,"audience":"filtered","conditions":[{"type":"city","op":"in","values":["İstanbul"]},` +
		`{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":30},{"type":"event","event":"purchase","op":"at_most","count":0,"within_days":30}]}`
	email = `{"email_subject":"Sepetin hazır","email_body":"Merhaba {{first_name}},\n\nSepetin <b>seni</b> bekliyor."}`
)

var now = time.Date(2026, 12, 30, 0, 15, 0, 0, time.FixedZone("TRT", 3*60*60))

// users, sahte kullanıcıların yazıldığı bir veritabanı açar.
func users(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := dbtest.Pool(t, dbtest.Schema(t))
	load := func(ctx context.Context, conn *pgx.Conn) error { return seed.Load(ctx, conn) }
	if err := migrations.Run(t.Context(), db, migrations.Composer(), backoff.Database, load); err != nil {
		t.Fatal(err)
	}
	return db
}

// answer, sahte Claude'un bir isteğe cevabıdır. status 200 değilse hata döner.
type answer struct {
	status     int
	stop, text string
	input      int
}

func says(text string) answer { return answer{status: 200, stop: "end_turn", text: text, input: 7} }

// claude cevapları sırayla verir ve gelen istekleri biriktirir. Hatanın içine key'i, her
// cevabın başlığına hesap kimliğini koyar: ikisi de dosyaya girmemelidir.
func claude(t *testing.T, recorder *eval.Recorder, answers ...answer) (llm.Model, *[]string) {
	t.Helper()
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(requests) == len(answers) {
			t.Errorf("fazladan istek geldi: %s", body)
			w.WriteHeader(400)
			return
		}
		a := answers[len(requests)]
		requests = append(requests, string(body))
		w.Header().Set("anthropic-organization-id", account)
		w.Header().Set("request-id", fmt.Sprintf("req_%d", len(requests)))
		switch {
		case a.status != 200:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(a.status)
			_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"api_error","message":"olmadı %s"}}`, key)
		case strings.Contains(string(body), `"stream":true`):
			claudetest.Stream(w, a.stop, a.text, 10)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","stop_reason":%q,
				"content":[{"type":"text","text":%q}],"usage":{"input_tokens":%d,"output_tokens":3}}`, a.stop, a.text, a.input)
		}
	}))
	t.Cleanup(server.Close)
	limits := llm.Limits{Request: 5 * time.Second, Total: 10 * time.Second, Retry: backoff.Policy{Base: time.Millisecond, Max: 2 * time.Millisecond}}
	recorder.Key = key
	return llm.New(key, "claude-haiku-5-5", limits, option.WithBaseURL(server.URL), option.WithMiddleware(recorder.Record)), &requests
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// section, raporda bir brief'in altında yazanlardır.
func section(t *testing.T, report string, no int) string {
	t.Helper()
	_, after, ok := strings.Cut(report, fmt.Sprintf("\n### %d. ", no))
	if !ok {
		t.Fatalf("%d. brief raporda yok:\n%s", no, report)
	}
	before, _, _ := strings.Cut(after, "\n### ")
	return before
}

func expect(t *testing.T, where, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s içinde %q yok:\n%s", where, want, text)
		}
	}
}

type line struct {
	Brief    int             `json:"brief"`
	Step     string          `json:"step"`
	Status   int             `json:"status"`
	ID       string          `json:"request_id"`
	Input    int             `json:"input_tokens"`
	Output   int             `json:"output_tokens"`
	Request  json.RawMessage `json:"request"`
	Response any             `json:"response"`
}

// Düzelttirilen ilk cevaplar ve tekrarlar dahil her istek dosyadadır. Kural ve metin
// uygulamadaki kontrolden geçer: tanınmayan il ve uzun SMS düzelttirilir.
func TestEveryRequestIsRecorded(t *testing.T) {
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))

	db, dir, recorder := users(t), t.TempDir(), &eval.Recorder{}
	long, short := strings.Repeat("uzun ", 32)+"!", "Selam {{first_name}}, sepetin seni bekliyor"
	model, requests := claude(t, recorder,
		says(strings.Replace(example, "İstanbul", "<Atlantis>", 1)), says(example),
		answer{status: 429}, says(`{"sms_body":"`+long+`"}`), says(`{"sms_body":"`+short+`"}`),
		says(email))
	cases, err := eval.Cases()
	if err != nil {
		t.Fatal(err)
	}
	if err := eval.Write(t.Context(), db, model, recorder, cases[:1], dir, now); err != nil {
		t.Fatal(err)
	}

	raw := read(t, dir, "2026-12-30-0015-claude-haiku-5-5.jsonl")
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	steps := []string{"kitle", "kitle", "sms", "sms", "sms", "email"}
	if len(lines) != len(steps) || len(*requests) != len(steps) {
		t.Fatalf("%d satır, %d istek; beklenen %d", len(lines), len(*requests), len(steps))
	}
	for i, step := range steps {
		var got line
		if err := json.Unmarshal([]byte(lines[i]), &got); err != nil {
			t.Fatal(err)
		}
		status, input, output := 200, 1, 9 // sahte akışın token sayıları
		if step == "kitle" {
			input, output = 7, 3
		}
		if i == 2 {
			status, input, output = 429, 0, 0
		}
		if got.Brief != 1 || got.Step != step || got.Status != status || got.ID != fmt.Sprintf("req_%d", i+1) || got.Input != input || got.Output != output {
			t.Errorf("%d. satır yanlış: %+v", i+1, got)
		}
		if string(got.Request) != (*requests)[i] {
			t.Errorf("%d. istek Claude'a gidenle aynı değil:\n%s\n%s", i+1, got.Request, (*requests)[i])
		}
	}
	expect(t, "ilk kitle cevabı", lines[0], "<Atlantis>") // "\u003c" değil, okunabilir hali
	expect(t, "kitle düzeltmesi", lines[1], `\"problem\"`)
	expect(t, "ilk SMS cevabı", lines[3], "uzun uz") // akış 10 harflik parçalardır
	expect(t, "SMS düzeltmesi", lines[4], `\"problem\"`)

	report := read(t, dir, "2026-12-30-0015-claude-haiku-5-5.md")
	expect(t, "rapor", report, "# Eval: claude-haiku-5-5", "30.12.2026 00:15",
		"1 brief'ten kural çıktı, 0 brief'te soru soruldu, 0 brief hata yüzünden cevapsız kaldı. Kaydedilemeyen metin: 0.",
		"| kitle | 2 | 14 | 6 |", "| sms | 3 | 2 | 18 |", "| email | 1 | 1 | 9 |")
	expect(t, "1. brief", section(t, report, 1), cases[0].Brief, "**Doğru cevap:** "+cases[0].Expected,
		"şehir İstanbul + son 30 günde en az 1 sepete ekleme + son 30 günde 0 alışveriş",
		"200 eşleşti, SMS 135, email 153", short, "Konu: Sepetin hazır", "Merhaba {{first_name}},\n\nSepetin <b>seni</b> bekliyor.",
		"(2 istek)", " 5 parça (3 istek)", // düzelttirilen ilk metnin parçaları sayılmaz
		"**Kitle (doğru / yanlış):**", "**Metin (temiz / uydurma var):**")
	if strings.Contains(report, long) || strings.Contains(report, "doğruluğunu ölçmez") {
		t.Errorf("raporda kaydedilmeyen metin veya mock uyarısı var:\n%s", report)
	}
	for name, text := range map[string]string{"ham kayıt": raw, "rapor": report, "log": log.String()} {
		if strings.Contains(text, key) || strings.Contains(text, account) {
			t.Errorf("%s içinde key veya hesap kimliği var", name)
		}
	}
	for _, private := range []string{cases[0].Brief, short, "Sepetin hazır"} {
		if strings.Contains(log.String(), private) {
			t.Errorf("logda brief veya metin var: %q", private)
		}
	}
}

// Cevap alınamayan brief "sordu" gibi görünürse okuyan onu doğru cevap sayar.
func TestFailureIsNotAQuestion(t *testing.T) {
	db, dir, recorder := users(t), t.TempDir(), &eval.Recorder{}
	down, broken := answer{status: 529}, says("bozuk")
	model, _ := claude(t, recorder,
		says(`{"status":"needs_clarification","question":"Hangi süre?","audience":null,"conditions":[]}`),
		down, down, down,
		answer{status: 200, stop: "refusal"},
		broken, broken,
		says(example), down, down, down, says(email))
	var cases []eval.Case
	for no := 1; no <= 5; no++ {
		cases = append(cases, eval.Case{No: no, Group: "yeni", Brief: fmt.Sprintf("Brief %d", no), Expected: "-"})
	}
	if err := eval.Write(t.Context(), db, model, recorder, cases, dir, now); err != nil {
		t.Fatal(err)
	}
	report := read(t, dir, "2026-12-30-0015-claude-haiku-5-5.md")
	expect(t, "rapor", report, "5 brief'in 5 tanesi soruldu",
		"1 brief'ten kural çıktı, 1 brief'te soru soruldu, 3 brief hata yüzünden cevapsız kaldı. Kaydedilemeyen metin: 1.")
	for no, want := range map[int]string{
		1: `sordu: "Hangi süre?"`,
		2: "hata: Claude şu an yoğun",
		3: "hata: Claude bu isteği yanıtlamadı",
		4: "hata: Claude bu brief'ten geçerli bir kitle çıkaramadı",
		5: "SMS kaydedilmedi: Claude şu an yoğun",
	} {
		expect(t, fmt.Sprintf("%d. brief", no), section(t, report, no), want)
	}
	expect(t, "5. brief", section(t, report, 5), "200 eşleşti", "Konu: Sepetin hazır")
	if strings.Count(report, "sordu:") != 1 {
		t.Errorf("hata soru gibi yazılmış:\n%s", report)
	}
	if strings.Contains(report+read(t, dir, "2026-12-30-0015-claude-haiku-5-5.jsonl"), key) {
		t.Error("key dosyaya yazılmış")
	}
}

// Yarıda kalan tur, o ana kadarki cevapları (ve harcanan token'ı) kaybetmez.
func TestInterruptedRunKeepsAnswers(t *testing.T) {
	db, dir, recorder := users(t), t.TempDir(), &eval.Recorder{}
	model, _ := claude(t, recorder, says(example), says(`{"sms_body":"Merhaba"}`), says(email), answer{status: 401})
	cases, _ := eval.Cases()
	if err := eval.Write(t.Context(), db, model, recorder, cases, dir, now); err == nil {
		t.Error("yarıda kalan tur başarılı göründü")
	}
	report := read(t, dir, "2026-12-30-0015-claude-haiku-5-5.md")
	expect(t, "rapor", report, "26 brief'in 1 tanesi soruldu", "Konu: Sepetin hazır")
	if n := strings.Count(read(t, dir, "2026-12-30-0015-claude-haiku-5-5.jsonl"), "\n"); n != 4 {
		t.Errorf("ham kayıtta %d satır var, beklenen 4", n)
	}
}

// Rapor kuralı yanlış anlatırsa okuyan da yanlış işaretler.
func TestReportDescribesTheRule(t *testing.T) {
	db, dir := users(t), t.TempDir()
	var cases []eval.Case
	want := []struct{ brief, rule string }{
		{"Herkese %10 indirim", "bütün kullanıcılar"},
		{"Ankara ve İzmir dışındaki erkeklere %15 indirim", "şehir Ankara, İzmir hariç + erkek"},
		{"İzmir'deki 50 yaş üstü kadınlara %15 indirim", "şehir İzmir + en az 50 yaş + kadın"},
		{"20-30 yaş arası gençlere %15 indirim", "20-30 yaş"},
		{"45 yaş ve altı, son 90 günde en az 2 kez alışveriş yapanlara %15 indirim", "en fazla 45 yaş + son 90 günde en az 2 alışveriş"},
		{"Son 7 günde en fazla 3 kez sepete ürün ekleyenlere %15 indirim", "son 7 günde en fazla 3 sepete ekleme"},
	}
	for i, w := range want {
		cases = append(cases, eval.Case{No: i + 1, Group: "yeni", Brief: w.brief, Expected: "-"})
	}
	if err := eval.Write(t.Context(), db, llm.Mock{}, &eval.Recorder{}, cases, dir, now); err != nil {
		t.Fatal(err)
	}
	report := read(t, dir, now.Format("2006-01-02-1504-")+campaign.SourceMock+".md")
	for i, w := range want {
		expect(t, w.brief, section(t, report, i+1), "**Çıkan cevap:** "+w.rule+"\n")
	}
}

// Yanlış key bütün brief'lerde aynı hatayı verir; ilkinde durulur, boş rapor kalmaz.
func TestWrongKeyStops(t *testing.T) {
	db, dir, recorder := users(t), t.TempDir(), &eval.Recorder{}
	model, requests := claude(t, recorder, answer{status: 401})
	cases, _ := eval.Cases()
	err := eval.Write(t.Context(), db, model, recorder, cases, dir, now)
	if err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") || strings.Contains(err.Error(), key) {
		t.Errorf("hata: %v", err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 || len(*requests) != 1 {
		t.Errorf("%d dosya kaldı, %d istek gitti", len(files), len(*requests))
	}
}

// Key'siz çalıştırma bütün brief'leri sorar ve ne ölçmediğini söyler. Aynı adlı dosya
// varsa durur: içinde okuyanın işaretleri olabilir.
func TestMockRunAndOldReports(t *testing.T) {
	db, dir := users(t), t.TempDir()
	cases, err := eval.Cases()
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]int{}
	for i, c := range cases {
		groups[c.Group]++
		if err := campaign.CheckBrief(c.Brief); err != nil || c.No != i+1 || c.Expected == "" {
			t.Errorf("%d. brief bozuk: %+v %v", i+1, c, err)
		}
	}
	if groups["bilinen"] != 14 || groups["yeni"] != 12 || len(cases) != 26 {
		t.Errorf("brief sayıları: %v", groups)
	}

	name := now.Format("2006-01-02-1504-") + campaign.SourceMock + ".md"
	if err := eval.Write(t.Context(), db, llm.Mock{}, &eval.Recorder{}, cases, dir, now); err != nil {
		t.Fatal(err)
	}
	report := read(t, dir, name)
	expect(t, "rapor", report, "26 brief'in 26 tanesi soruldu", "modelin doğruluğunu ölçmez", "## Bilinen brief'ler (14)", "## Yeni brief'ler (12)")
	for _, c := range cases {
		expect(t, "brief", section(t, report, c.No), c.Brief, c.Expected)
	}

	marked := report + "Alper'in işareti"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(marked), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := eval.Write(t.Context(), db, llm.Mock{}, &eval.Recorder{}, cases, dir, now); err == nil {
		t.Error("var olan raporun üstüne yazıldı")
	}
	if read(t, dir, name) != marked {
		t.Error("eski rapor değişti")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d dosya var, beklenen 1", len(files))
	}
}
