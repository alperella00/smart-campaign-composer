package api_test

import (
	"slices"
	"strings"
	"testing"

	"smart-campaign-composer/internal/campaign"
)

func emailText(subject, body string) campaign.Text {
	return campaign.Text{EmailSubject: &subject, EmailBody: &body}
}

// Taslağın brief'i "%30 indirim hatırlat". Her satırda hataların tamamı beklenir;
// fazladan hata da testi düşürür.
func TestGeneratedTextIsChecked(t *testing.T) {
	f, _ := setup(t)
	id := f.draft(inIzmir)
	g := f.start(id, 1)
	before := f.row(id)
	onlyBody := "Metin"
	for name, c := range map[string]struct {
		text    campaign.Text
		sources []string
		want    []string
	}{
		"doğru SMS":                 {smsText("Merhaba {{first_name}}, yüzde 30 indirim!"), nil, nil},
		"doğru email":               {emailText("{{city}} için %30", "{{first_name}}, sepetin bekliyor."), nil, nil},
		"uydurma indirim":           {smsText("%50 indirim"), nil, []string{"%50 indirim verilen bilgide yok"}},
		"uydurma link":              {emailText("Konu", "Tıkla: ornek.com/firsat"), nil, []string{"ornek.com/firsat linki verilen bilgide yok"}},
		"konuda uydurma indirim":    {emailText("%50", "Metin"), nil, []string{"%50 indirim verilen bilgide yok"}},
		"istekteki indirim ve link": {smsText("%40 indirim: ornek.com"), []string{"%40 yap, ornek.com ekle"}, nil},
		"istekte olmayan indirim":   {smsText("%50 indirim"), []string{"%40 yap", "Eski metin %45"}, []string{"%50 indirim verilen bilgide yok"}},
		"kayıtlı metindeki oran":    {smsText("%45 indirim"), []string{"kısalt", "Eski metin %45"}, nil},
		"Türkçe harfsiz yüzde":      {smsText("%20 indirim"), []string{"yuzde 20 yap"}, nil},
		"yarım oranlar birleşmez":   {smsText("%50 indirim"), []string{"indirim %", "50 kişi"}, []string{"%50 indirim verilen bilgide yok"}},
		"bilinmeyen değişken":       {smsText("{{coupon}}"), nil, []string{"SMS: bilinmeyen değişken {{coupon}}"}},
		"değişkene ek":              {smsText("{{first_name}}'e özel"), nil, []string{"SMS: {{first_name}} değişkenine ek getirilemez"}},
		"boş SMS":                   {smsText(" "), nil, []string{"SMS boş"}},
		"konusu gelmeyen email":     {campaign.Text{EmailBody: &onlyBody}, nil, []string{"Email konusu boş"}},
		// SMS alacakların en uzunu Mehmet (6). İzni olmayan 24 harfli kişi sayılmaz.
		"160 karakter":        {smsText("{{first_name}} " + strings.Repeat("ş", 153)), nil, nil},
		"161 karakter":        {smsText("{{first_name}} " + strings.Repeat("ş", 154)), nil, []string{"SMS 1 kişide 160 karakteri aşıyor, en uzunu 161 karakter"}},
		"80 karakterlik konu": {emailText(strings.Repeat("ş", 80), "Metin"), nil, nil},
		"81 karakterlik konu": {emailText(strings.Repeat("ş", 81), "Metin"), nil, []string{"Email konusu 2 kişide 80 karakteri aşıyor, en uzunu 81 karakter"}},
		"hepsi birden": {smsText("{{coupon}} %50 ornek.com " + strings.Repeat("ş", 160)), nil, []string{
			"SMS: bilinmeyen değişken {{coupon}}", "%50 indirim verilen bilgide yok", "ornek.com linki verilen bilgide yok",
			"SMS 2 kişide 160 karakteri aşıyor, en uzunu 185 karakter"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := g.Check(t.Context(), now, c.text, c.sources...)
			if err != nil || !slices.Equal(got, c.want) {
				t.Fatalf("hatalar %q (%v)\nbeklenen %q", got, err, c.want)
			}
		})
	}
	if after := f.row(id); after != before {
		t.Fatalf("kontrol satırı değiştirdi\nönce  %s\nsonra %s", before, after)
	}

	_, err := f.start(f.draft(""), 1).Check(t.Context(), now, smsText("Metin"))
	expectCode(t, err, campaign.NotReady)
}

func TestInputLimitsCountCharacters(t *testing.T) {
	for name, c := range map[string]struct {
		check func(string) error
		text  string
		want  string // boşsa geçer
	}{
		"2.000 karakterlik brief": {campaign.CheckBrief, strings.Repeat("ş", 2000), ""},
		"2.001 karakterlik brief": {campaign.CheckBrief, strings.Repeat("ş", 2001), "Brief en fazla 2000 karakter olabilir, şu an 2001"},
		"boş brief":               {campaign.CheckBrief, " \n", "Brief boş"},
		"500 karakterlik istek":   {campaign.CheckRequest, strings.Repeat("ş", 500), ""},
		"501 karakterlik istek":   {campaign.CheckRequest, strings.Repeat("ş", 501), "İstek en fazla 500 karakter olabilir, şu an 501"},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.check(c.text)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			expectCode(t, err, campaign.BadInput)
			if err.Error() != c.want {
				t.Fatalf("mesaj %q, beklenen %q", err, c.want)
			}
		})
	}
}
