package campaign

import (
	"context"
	"fmt"
	"time"

	"smart-campaign-composer/internal/audience"
)

// Check, Claude'un yazdığı metindeki hataları döner; boş liste metnin kaydedilebileceğini
// söyler. Yalnızca t'de gelen kanala bakar. Bütün hatalar birlikte döner, çünkü Claude'un
// tek düzeltme hakkı vardır.
//
// İnsanın metninde uyarı olan indirim ve link burada hatadır (Karar 5): yalnızca brief'te
// veya sources'ta geçen kabul edilir. "Ne değişsin?" isteği ve kayıtlı metin sources ile gelir.
func (g Generation) Check(ctx context.Context, now time.Time, t Text, sources ...string) ([]string, error) {
	c := g.Campaign
	c.SendSMS, c.SendEmail = t.SMSBody != nil, t.EmailSubject != nil || t.EmailBody != nil
	// Email'in yarısı gelmediyse kayıtlı metin sayılmaz, "boş" hatası çıkar.
	c.SMSBody, c.EmailSubject, c.EmailBody = value(t.SMSBody), value(t.EmailSubject), value(t.EmailBody)
	problems := c.problems()

	// Metinler birleştirilmeden tek tek taranır; biri "%" ile bitip diğeri "30" ile
	// başlasa olmayan bir oran görülürdü.
	rates, addresses := Discounts(c.Brief), Links(c.Brief)
	for _, source := range sources {
		rates, addresses = append(rates, Discounts(source)...), append(addresses, Links(source)...)
	}
	var usedRates, usedAddresses []string
	for _, text := range []string{c.SMSBody, c.EmailSubject, c.EmailBody} {
		usedRates, usedAddresses = append(usedRates, Discounts(text)...), append(usedAddresses, Links(text)...)
	}
	for _, rate := range missing(usedRates, rates) {
		problems = append(problems, fmt.Sprintf("%%%s indirim verilen bilgide yok", rate))
	}
	for _, address := range missing(usedAddresses, addresses) {
		problems = append(problems, fmt.Sprintf("%s linki verilen bilgide yok", address))
	}

	if c.Rule == nil {
		return nil, notReady("Kitle belirlenmemiş")
	}
	rule, err := audience.Parse(c.Rule)
	if err != nil {
		return nil, notReady("Kitle kuralı geçersiz: " + err.Error())
	}
	people, err := recipients(ctx, g.db, rule, now)
	if err != nil {
		return nil, err
	}
	sms := lengthCheck{field: "SMS", limit: maxSMS}
	subjects := lengthCheck{field: "Email konusu", limit: maxSubject}
	for _, p := range people {
		if p.SMSConsent {
			sms.add(fill(c.SMSBody, p))
		}
		if p.EmailConsent {
			subjects.add(fill(c.EmailSubject, p))
		}
	}
	for _, l := range []lengthCheck{sms, subjects} {
		if l.over > 0 {
			problems = append(problems, l.summary())
		}
	}
	return problems, nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
