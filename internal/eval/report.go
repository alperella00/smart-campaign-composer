package eval

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"smart-campaign-composer/internal/campaign"
)

// render raporu Markdown olarak yazar.
func render(model string, now time.Time, asked int, results []result, calls []call) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	line("# Eval: %s\n", model)
	var rules, questions, failures, unwritten int
	for _, r := range results {
		switch {
		case r.Question != "":
			questions++
		case r.Problem != "":
			failures++
		default:
			rules++
		}
		for _, t := range r.Texts {
			if t.Problem != "" {
				unwritten++
			}
		}
	}
	line("%s. %d brief'in %d tanesi soruldu, her biri bir kez.\n", now.Format("02.01.2006 15:04"), asked, len(results))
	line("%d brief'ten kural çıktı, %d brief'te soru soruldu, %d brief hata yüzünden cevapsız kaldı. Kaydedilemeyen metin: %d.\n",
		rules, questions, failures, unwritten)
	if model == campaign.SourceMock {
		line("**Bu rapor modelin doğruluğunu ölçmez.** API key verilmediği için cevapları Claude değil, mock LLM yazdı. Yalnızca aracın çalıştığını gösterir.\n")
	}
	line("Araç puan vermez. Her brief'in doğru cevabı, çıkan cevabın üstünde yazar; \"Kitle\" ve \"Metin\" satırlarını okuyan kişi doldurur.\n")
	if len(calls) > 0 {
		line("| Adım | İstek | Girdi token | Çıktı token | Tek istek süresi |\n|---|---|---|---|---|")
		for _, step := range []string{"kitle", "sms", "email"} {
			var count, input, output int
			var took []float64
			for _, c := range calls {
				if c.Step == step {
					count, input, output, took = count+1, input+c.InputTokens, output+c.OutputTokens, append(took, c.Seconds)
				}
			}
			if count > 0 {
				line("| %s | %d | %d | %d | %s-%s sn |", step, count, input, output, decimal(slices.Min(took)), decimal(slices.Max(took)))
			}
		}
		line("\nHer isteğin ve cevabın ham hali aynı adlı `.jsonl` dosyasındadır.\n")
	}

	for _, group := range []string{"bilinen", "yeni"} {
		var members []result
		for _, r := range results {
			if r.Group == group {
				members = append(members, r)
			}
		}
		if len(members) == 0 {
			continue
		}
		line("## %s brief'ler (%d)\n", strings.ToUpper(group[:1])+group[1:], len(members))
		for _, r := range members {
			line("### %d. %s\n", r.No, r.Brief)
			line("- **Doğru cevap:** %s", r.Expected)
			switch {
			case r.Question != "":
				line("- **Çıkan cevap:** sordu: \"%s\"", r.Question)
			case r.Problem != "":
				line("- **Çıkan cevap:** hata: %s", r.Problem)
			default:
				line("- **Çıkan cevap:** %s", describe(r.Rule))
				line("- **Kişi:** %d eşleşti, SMS %d, email %d", r.Reach.Matched, r.Reach.SMS, r.Reach.Email)
				line("- **Ham kural:** `%s`", r.Rule)
			}
			line("- **Süre:** %s", timing(r, calls))
			for _, t := range r.Texts {
				line("\n%s", show(t))
			}
			line("\n**Kitle (doğru / yanlış):**\n")
			if len(r.Texts) > 0 {
				line("**Metin (temiz / uydurma var):**\n")
			}
		}
	}
	return b.String()
}

func show(t text) string {
	name := map[string]string{"sms": "SMS", "email": "Email"}[t.Channel]
	if t.Problem != "" {
		return fmt.Sprintf("%s kaydedilmedi: %s", name, t.Problem)
	}
	body := t.Body
	if t.Channel == "email" {
		body = "Konu: " + t.Subject + "\n\n" + body
	}
	shown := fmt.Sprintf("%s:\n```text\n%s\n```", name, body)
	if len(t.Warnings) > 0 {
		shown += "\nUyarı: " + strings.Join(t.Warnings, "; ")
	}
	return shown
}

// timing, pazarlamacının beklediği süreyi ve akışın görünümünü yazar.
func timing(r result, calls []call) string {
	again := func(step string) string {
		n := 0
		for _, c := range calls {
			if c.Brief == r.No && c.Step == step {
				n++
			}
		}
		if n > 1 {
			return fmt.Sprintf(" (%d istek)", n)
		}
		return ""
	}
	parts := []string{fmt.Sprintf("kitle %s sn%s", decimal(r.Took.Seconds()), again("kitle"))}
	for _, t := range r.Texts {
		if n := len(t.Parts); n > 0 {
			parts = append(parts, fmt.Sprintf("%s ilk parça %s, son parça %s sn, %d parça%s", t.Channel,
				decimal(t.Parts[0].Seconds()), decimal(t.Parts[n-1].Seconds()), n, again(t.Channel)))
		}
	}
	return strings.Join(parts, "; ")
}

// describe kuralı ekrandaki sözlerle yazar.
func describe(raw json.RawMessage) string {
	var rule struct {
		Audience   string
		Conditions []struct {
			Type, Op, Event, Value string
			Values                 []string
			Count                  int
			Within                 int `json:"within_days"`
			Min, Max               *int
		}
	}
	if err := json.Unmarshal(raw, &rule); err != nil {
		return "okunamadı: " + err.Error()
	}
	if rule.Audience == "all" {
		return "bütün kullanıcılar"
	}
	var parts []string
	for _, c := range rule.Conditions {
		var part string
		switch c.Type {
		case "city":
			if part = "şehir " + strings.Join(c.Values, ", "); c.Op == "not_in" {
				part += " hariç"
			}
		case "event":
			event := map[string]string{"cart_add": "sepete ekleme", "purchase": "alışveriş"}[c.Event]
			times := fmt.Sprintf("en fazla %d", c.Count)
			if c.Op == "at_least" {
				times = fmt.Sprintf("en az %d", c.Count)
			} else if c.Count == 0 {
				times = "0"
			}
			part = fmt.Sprintf("son %d günde %s %s", c.Within, times, event)
		case "age":
			switch {
			case c.Min == nil:
				part = fmt.Sprintf("en fazla %d yaş", *c.Max)
			case c.Max == nil:
				part = fmt.Sprintf("en az %d yaş", *c.Min)
			default:
				part = fmt.Sprintf("%d-%d yaş", *c.Min, *c.Max)
			}
		case "gender":
			part = map[string]string{"female": "kadın", "male": "erkek"}[c.Value]
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " + ")
}

func decimal(seconds float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", seconds), ".", ",", 1)
}
