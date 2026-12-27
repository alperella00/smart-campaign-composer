package llm

import (
	"context"
	"encoding/json"
	"strings"

	"smart-campaign-composer/internal/backoff"
	"smart-campaign-composer/internal/campaign"
)

// Write hazır bir şablonu brief'teki ilk indirim oranı ve linkle doldurur. Claude gibi JSON
// yazar, parça parça akıtır ve aynı kontrolden geçer.
func (m Mock) Write(ctx context.Context, job Job, out Output) (campaign.Text, error) {
	if job.Request != "" {
		// Metni değiştirmiş gibi yapmaz.
		return campaign.Text{}, &Failure{Problem: MockLimit,
			Detail: "Mock LLM istenen değişikliği yapamaz. Metni elle düzenleyin veya ANTHROPIC_API_KEY ekleyip Claude'u kullanın"}
	}
	raw, err := mockText(job)
	if err != nil {
		return campaign.Text{}, err
	}
	p := newPreview(job.Channel, out.Show)
	for _, word := range strings.SplitAfter(raw, " ") {
		if err := backoff.Sleep(ctx, m.Pause); err != nil {
			return campaign.Text{}, err
		}
		p.add(word)
	}
	return readText(Answer{Stop: "end_turn", Text: raw}, job.Channel, out.Check)
}

func mockText(job Job) (string, error) {
	news, call := "sana özel bir fırsatımız var.", "Fırsatı kaçırma!"
	subject := "sana özel bir fırsatımız var"
	if cartInRule(job.Rule) {
		news, call = "sepetindeki ürünler seni bekliyor.", "Alışverişini şimdi tamamla!"
		subject = "sepetindeki ürünler seni bekliyor"
	}
	if rates := campaign.Discounts(job.Brief); len(rates) > 0 {
		call = "%" + rates[0] + " indirimi kaçırma!"
	}
	sms := "Merhaba {{first_name}}, " + news + " " + call
	text := campaign.Text{SMSBody: &sms}
	if job.Channel == "email" {
		body := "Merhaba {{first_name}},\n\n" + strings.ToUpper(news[:1]) + news[1:] + "\n\n" + call
		if links := campaign.Links(job.Brief); len(links) > 0 {
			body += "\n\n" + links[0]
		}
		subject = "{{first_name}}, " + subject
		text = campaign.Text{EmailSubject: &subject, EmailBody: &body}
	}
	raw, err := json.Marshal(text) // alan sırası Claude'unki gibidir: konu gövdeden önce akar
	return string(raw), err
}

// cartInRule: kural sepete ekleyenleri seçiyorsa metin sepeti hatırlatır.
func cartInRule(raw json.RawMessage) bool {
	var rule struct {
		Conditions []struct {
			Event string `json:"event"`
			Op    string `json:"op"`
		} `json:"conditions"`
	}
	if json.Unmarshal(raw, &rule) != nil {
		return false
	}
	for _, c := range rule.Conditions {
		if c.Event == "cart_add" && c.Op == "at_least" {
			return true
		}
	}
	return false
}
