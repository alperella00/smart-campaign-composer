package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	samplesFile   = "../../web/testdata/replies.ts"
	samplesHeader = `// Bu dosyayı Go testi gerçek API'den yazar, elle değiştirme: make samples
import type { Samples } from './types'

export const replies: Samples = `
)

// TestSamples: ekran testleri API'nin gerçekten verdiği cevaplarla çalışır. API değişip
// dosya eskirse bu test düşer. UPDATE_SAMPLES=1 dosyayı yeniden yazar.
func TestSamples(t *testing.T) {
	f, _ := setup(t)
	now := f.samples()
	if os.Getenv("UPDATE_SAMPLES") != "" {
		raw, err := json.MarshalIndent(now, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(samplesFile, []byte(samplesHeader+string(raw)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(samplesFile)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := strings.CutPrefix(string(raw), samplesHeader)
	if !ok {
		t.Fatal("dosyanın başı değişmiş")
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(body), &saved); err != nil {
		t.Fatal(err)
	}
	inAPI, inFile := map[string][]string{}, map[string][]string{}
	shape("", now, inAPI)
	shape("", saved, inFile)
	for path := range maps.Keys(inAPI) {
		if _, ok := inFile[path]; !ok {
			t.Errorf("%s API'de var, dosyada yok", path)
		}
	}
	for path, want := range inFile {
		if got, ok := inAPI[path]; !ok {
			t.Errorf("%s dosyada var, API'de yok", path)
		} else if !slices.Equal(got, want) {
			t.Errorf("%s: API'de %v, dosyada %v", path, got, want)
		}
	}
	// Doldurma iki yerde yazılıdır (Go ve ekran); burada değerler de aynı olmalıdır.
	if !reflect.DeepEqual(now["fills"], saved["fills"]) {
		t.Errorf("doldurulmuş metinler: API'de %v, dosyada %v", now["fills"], saved["fills"])
	}
	if t.Failed() {
		t.Log("API bilerek değiştiyse: make samples")
	}
}

// fixed alanların değeri de karşılaştırılır, çünkü ekran bunlara bakarak karar verir.
// Diğerlerinde numara, saat ve metin değişebileceği için yalnızca ad ve tip karşılaştırılır.
var fixed = []string{"status", "code", "type", "op", "audience", "event", "field", "everyone", "generating"}

// shape, her alanın yolunu ve tipini toplar: "created.body.reach.sms" → "float64".
func shape(path string, value any, into map[string][]string) {
	add := func(kind string) {
		if !slices.Contains(into[path], kind) {
			into[path] = append(into[path], kind)
			slices.Sort(into[path])
		}
	}
	switch v := value.(type) {
	case map[string]any:
		add("nesne")
		for name, field := range v {
			shape(path+"."+name, field, into)
		}
	case []any:
		add(fmt.Sprintf("liste, boş: %t", len(v) == 0))
		for _, item := range v {
			shape(path+"[]", item, into)
		}
	case string:
		if strings.HasPrefix(v, "event: ") {
			shape(path, events(v), into)
			return
		}
		add(kind(path, value))
	default:
		add(kind(path, value))
	}
}

func kind(path string, value any) string {
	if slices.Contains(fixed, path[strings.LastIndex(path, ".")+1:]) {
		return fmt.Sprintf("%v", value)
	}
	return fmt.Sprintf("%T", value)
}

// events, akan cevabı olay adlarının sırasına ve her olayın alanlarına çevirir.
func events(raw string) map[string]any {
	found := map[string]any{}
	var order []string
	for _, event := range strings.Split(strings.TrimSuffix(raw, "\n\n"), "\n\n") {
		first, second, _ := strings.Cut(event, "\n")
		name := strings.TrimPrefix(first, "event: ")
		if len(order) == 0 || order[len(order)-1] != name {
			order = append(order, name)
		}
		var data any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(second, "data: ")), &data); err != nil {
			data = "okunamadı: " + event
		}
		list, _ := found[name].([]any)
		found[name] = append(list, data)
	}
	found["event"] = strings.Join(order, " ")
	return found
}

// samples, ekranın karşılaşacağı her cevabı bir kez alır.
func (f fixture) samples() map[string]any {
	f.t.Helper()
	reply := func(f fixture, method, path, body string) map[string]any {
		f.t.Helper()
		status, got := f.fetch(method, path, body)
		return map[string]any{"status": float64(status), "body": got}
	}
	stream := func(f fixture, id int64, body map[string]any) string {
		f.t.Helper()
		raw, _ := json.Marshal(body)
		res, err := http.Post(fmt.Sprintf("%s/api/campaigns/%d/generate", f.url, id), "application/json", strings.NewReader(string(raw)))
		if err != nil {
			f.t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		text, err := io.ReadAll(res.Body)
		if err != nil {
			f.t.Fatal(err)
		}
		return string(text)
	}
	const brief = `{"brief":"İzmir'deki müşterilere %30 indirim"}`
	every := says(`{"status":"ok","question":null,"audience":"filtered","conditions":[
		{"type":"city","op":"not_in","values":["Ankara"]},
		{"type":"event","event":"cart_add","op":"at_least","count":1,"within_days":30},
		{"type":"event","event":"purchase","op":"at_most","count":0,"within_days":30},
		{"type":"age","min":18,"max":25},{"type":"gender","value":"female"}]}`)
	all := map[string]any{
		"created":                      reply(f, "POST", "/api/campaigns", brief),
		"created_everyone":             reply(f, "POST", "/api/campaigns", `{"brief":"Herkese %30 indirim"}`),
		"created_with_every_condition": reply(f.withClaude(claude(f.t, every)), "POST", "/api/campaigns", brief),
	}

	path := func(id int64) string { return fmt.Sprintf("/api/campaigns/%d", id) }
	id := f.draft(inIzmir)
	all["edited"] = reply(f, "PATCH", path(id), `{"version":1,"sms_body":"%50 indirim {{kupon}}"}`)
	g := f.start(id, 2)
	rejected := map[string]any{"generating": reply(f, "PATCH", path(id), `{"version":2,"sms_body":"Elle"}`)}
	if err := g.Release(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	rejected["stale_version"] = reply(f, "PATCH", path(id), `{"version":1,"sms_body":"Elle"}`)
	rejected["not_ready"] = reply(f, "POST", path(id)+"/approve", `{"version":2}`)
	rejected["not_found"] = reply(f, "GET", path(id+1000), "")
	rejected["bad_input"] = reply(f, "POST", "/api/campaigns", `{"brief":" "}`)
	rejected["needs_clarification"] = reply(f, "POST", "/api/campaigns", `{"brief":"VIP müşterilere %30 indirim"}`)
	rejected["needs_confirm_all"] = reply(f, "POST", path(f.draft(everyone))+"/approve", `{"version":1}`)
	rejected["llm_unauthorized"] = reply(f.withClaude(claude(f.t, answer{401, "", ""})), "POST", "/api/campaigns", brief)
	rejected["llm_unavailable"] = reply(f.withClaude(claude(f.t, answer{529, "", ""})), "POST", "/api/campaigns", brief)
	all["rejected"] = rejected

	good, bad := sms("Selam {{first_name}}, %30 indirim"), sms("Selam {{kupon}}")
	written := f.create("İzmir'deki müşterilere %30 indirim").ID
	all["streams"] = map[string]any{
		"sms":       stream(f, written, write(1, "sms")),
		"email":     stream(f, written, write(2, "email")),
		"corrected": stream(f.withClaude(claude(f.t, bad, good)), f.draft(inIzmir), write(1, "sms")),
		"invalid":   stream(f.withClaude(claude(f.t, bad)), f.draft(inIzmir), write(1, "sms")),
		"cut":       stream(f.withClaude(claude(f.t, answer{200, "", good.text})), f.draft(inIzmir), write(1, "sms")),
	}
	all["ready"] = reply(f, "GET", path(written), "")
	all["approved"] = reply(f, "POST", path(written)+"/approve", `{"version":3}`)
	rejected["already_approved"] = reply(f, "PATCH", path(written), `{"version":3,"sms_body":"Elle"}`)
	all["sending"] = reply(f, "GET", path(written), "")
	f.exec("UPDATE channels SET paused_until = '2100-01-01T00:00:00Z', pause_reason = 'Unauthorized' WHERE name = 'sms'")
	all["paused"] = reply(f, "GET", path(written), "")
	f.exec("UPDATE channels SET paused_until = NULL, pause_reason = NULL")
	f.exec("UPDATE messages SET status = 'sent', first_claimed_at = now(), finish_reason = 'accepted' WHERE campaign_id = $1", written)
	f.exec("UPDATE campaigns SET status = 'completed', completed_at = now() WHERE id = $1", written)
	all["completed"] = reply(f, "GET", path(written), "")
	f.exec("UPDATE campaigns SET created_at = '2018-06-15T09:00:00Z'") // dosya her yazılışta değişmesin
	all["recent"] = reply(f, "GET", "/api/campaigns", "")
	all["fills"] = f.fills()
	return all
}

// fills, onayın gerçekten yazdığı mesajlardır: şablon, kişi, doldurulmuş hali ve uzunluğu.
// Ekranın doldurması aynı sonucu vermelidir.
func (f fixture) fills() []any {
	f.t.Helper()
	templates := map[string]string{
		"sms_body":      "Selam {{first_name}}, {{city}} mağazasında %30 indirim 🎉",
		"email_subject": "{{first_name}}, {{city}} seni bekliyor",
		"email_body":    "\n {{first_name}} 👋 Bu metin isimle başlıyor.\n{{first_name}}, {{city}} ve {{city}}!",
	}
	id := f.draft(everyone)
	raw, _ := json.Marshal(map[string]any{"version": 1, "sms_body": templates["sms_body"],
		"email_subject": templates["email_subject"], "email_body": templates["email_body"]})
	if status, got := f.fetch("PATCH", fmt.Sprintf("/api/campaigns/%d", id), string(raw)); status != 200 {
		f.t.Fatal(got)
	}
	if got := f.approve(id, `{"version":2,"confirm_all":true}`); got.SMS != 3 || got.Email != 3 {
		f.t.Fatalf("onay: %+v", got)
	}
	rows, err := f.db.Query(f.t.Context(), `SELECT t.field, u.first_name, u.city, t.text
		FROM messages m JOIN users u ON u.id = m.user_id
		CROSS JOIN LATERAL (VALUES ('sms_body', 'sms', m.body), ('email_subject', 'email', m.subject), ('email_body', 'email', m.body)) AS t (field, channel, text)
		WHERE m.campaign_id = $1 AND t.channel = m.channel ORDER BY t.field, u.id`, id)
	if err != nil {
		f.t.Fatal(err)
	}
	var found []any
	var field, city, text string
	var name *string
	if _, err := pgx.ForEachRow(rows, []any{&field, &name, &city, &text}, func() error {
		person := map[string]any{"first_name": nil, "city": city}
		if name != nil {
			person["first_name"] = *name
		}
		found = append(found, map[string]any{"template": templates[field], "person": person,
			"text": text, "length": float64(utf8.RuneCountInString(text))})
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	return found
}
