package llm_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"smart-campaign-composer/internal/llm"
)

const (
	conditions = `[{"type":"city","op":"in","values":["istanbul"]}]`
	good       = `{"status":"ok","question":null,"audience":"filtered","conditions":` + conditions + `}`
)

func TestReadAudience(t *testing.T) {
	for name, c := range map[string]struct{ text, rule, question string }{
		"kural":             {good, `{"audience":"filtered","conditions":[{"type":"city","op":"in","values":["İstanbul"]}]}`, ""},
		"harf farkı":        {strings.NewReplacer(`"ok"`, `"OK"`, `"filtered"`, `"Filtered"`, `"in"`, `"In"`).Replace(good), `{"audience":"filtered","conditions":[{"type":"city","op":"in","values":["İstanbul"]}]}`, ""},
		"herkes":            {`{"status":"ok","question":null,"audience":"all","conditions":[]}`, `{"audience":"all","conditions":[]}`, ""},
		"boş yaş sınırı":    {`{"status":"ok","question":null,"audience":"filtered","conditions":[{"type":"age","min":50,"max":null}]}`, `{"audience":"filtered","conditions":[{"type":"age","min":50}]}`, ""},
		"belirsiz":          {`{"status":"needs_clarification","question":" Hangi süre? ","audience":null,"conditions":[]}`, "", "Hangi süre?"},
		"belirsiz, kurallı": {`{"status":"Needs_Clarification","question":"Hangi süre?","audience":"filtered","conditions":` + conditions + `}`, "", "Hangi süre?"},
		"desteklenmiyor":    {`{"status":"unsupported","question":"Harcama tutarı yok","audience":"all","conditions":[]}`, "", "Harcama tutarı yok"},
		"soru boş":          {`{"status":"unsupported","question":null,"audience":null,"conditions":[]}`, "", "Brief'ten kitle çıkarılamadı"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := llm.ReadAudience(llm.Answer{Stop: "end_turn", Text: c.text})
			if err != nil {
				t.Fatal(err)
			}
			rule, err := json.Marshal(got.Rule)
			if c.rule == "" {
				if err == nil {
					t.Fatalf("soru sorulurken kural da döndü: %s", rule)
				}
			} else if err != nil || string(rule) != c.rule {
				t.Fatalf("kural %s (%v), beklenen %s", rule, err, c.rule)
			}
			if (got.Question == "") != (c.question == "") || !strings.HasPrefix(got.Question, c.question) {
				t.Fatalf("soru %q, beklenen %q", got.Question, c.question)
			}
		})
	}
}

func TestUnusableAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		stop, text string
		want       llm.Problem
		detail     string
	}{
		// Bitiş nedeni önce gelir: içindeki JSON geçerli olsa da kullanılmaz.
		"ret":                  {"refusal", good, llm.Refused, ""},
		"token sınırı":         {"max_tokens", good, llm.CutOff, ""},
		"şemaya uydurulamadı":  {"schema_enforcement_failed", good, llm.Unenforced, ""},
		"bağlam doldu":         {"model_context_window_exceeded", good, llm.Unexpected, "model_context_window_exceeded"},
		"yeni bir neden":       {"daha_bilinmeyen", good, llm.Unexpected, "daha_bilinmeyen"},
		"neden yok":            {"", good, llm.Unexpected, ""},
		"ret metni JSON değil": {"refusal", "Yardımcı olamam", llm.Refused, ""},
		"bozuk JSON":           {"end_turn", good[:40], llm.Invalid, "okunamadı"},
		"boş cevap":            {"end_turn", "", llm.Invalid, "okunamadı"},
		"JSON'dan önce metin":  {"end_turn", "İşte kural: " + good, llm.Invalid, "okunamadı"},
		"JSON'dan sonra metin": {"end_turn", good + " Umarım yardımcı olur", llm.Invalid, "fazladan"},
		"bilinmeyen alan":      {"end_turn", strings.Replace(good, `"question":null`, `"sql":"SELECT 1"`, 1), llm.Invalid, "sql"},
		"status yok":           {"end_turn", strings.Replace(good, `"status":"ok",`, "", 1), llm.Invalid, "status"},
		"tanınmayan status":    {"end_turn", strings.Replace(good, `"ok"`, `"maybe"`, 1), llm.Invalid, "maybe"},
		"audience null":        {"end_turn", strings.Replace(good, `"filtered"`, "null", 1), llm.Invalid, "audience"},
		"koşullar yok":         {"end_turn", `{"status":"ok","question":null,"audience":"all"}`, llm.Invalid, "conditions eksik"},
		"boş koşul":            {"end_turn", strings.Replace(good, conditions, "[]", 1), llm.Invalid, "koşul sayısı 0"},
		"bilinmeyen şehir":     {"end_turn", strings.Replace(good, "istanbul", "Atlantis", 1), llm.Invalid, "Atlantis"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := llm.ReadAudience(llm.Answer{Stop: c.stop, Text: c.text})
			var failure *llm.Failure
			if !errors.As(err, &failure) || failure.Problem != c.want || !strings.Contains(failure.Detail, c.detail) {
				t.Fatalf("%+v, hata %v; beklenen %s, %q", got, err, c.want, c.detail)
			}
			if rule, err := json.Marshal(got.Rule); err == nil {
				t.Fatalf("kullanılamayan cevaptan kural çıktı: %s", rule)
			}
		})
	}
}

// Haiku düşünmesini cevaptan önce ayrı bir parça olarak yollar.
func TestThinkingIsNotPartOfTheAnswer(t *testing.T) {
	var message anthropic.Message
	if err := json.Unmarshal([]byte(`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[
		{"type":"thinking","thinking":"önce şehre bakayım","signature":"x"},{"type":"text","text":"{}"}]}`), &message); err != nil {
		t.Fatal(err)
	}
	if got := llm.AnswerOf(&message); got != (llm.Answer{Stop: "end_turn", Text: "{}"}) {
		t.Fatalf("cevap: %+v", got)
	}
}
