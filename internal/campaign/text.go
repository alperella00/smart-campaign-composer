package campaign

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"smart-campaign-composer/internal/audience"
)

const (
	maxSMS     = 160
	maxSubject = 80
	maxBrief   = 2000
	maxRequest = 500
	nameless   = "değerli müşterimiz"
)

var (
	placeholder = regexp.MustCompile(`\{\{[^{}]*\}\}`)
	discount    = regexp.MustCompile(`(?i)(?:%\s*|y[üu]zde\s+)(\d{1,3})|(\d{1,3})%`)
	either      = regexp.MustCompile(`(?i)\b(?:veya|yada|ya\s+da)\b`)
	link        = regexp.MustCompile(`(?i)(?:https?://|www\.)\S+|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|net|org|tr|io|co|app|shop)\b\S*`)
)

// CheckBrief, Claude'a gidemeyecek brief'i reddeder. Kilit alınmadan önce çağrılır.
func CheckBrief(brief string) error { return checkInput("Brief", brief, maxBrief) }

// CheckRequest aynısını "Ne değişsin?" isteği için yapar.
func CheckRequest(request string) error { return checkInput("İstek", request, maxRequest) }

func checkInput(field, text string, limit int) error {
	if strings.TrimSpace(text) == "" {
		return &Rejection{Code: BadInput, Message: field + " boş"}
	}
	if strings.ContainsRune(text, 0) { // Postgres saklayamaz; Claude'a boşuna gidilmesin
		return &Rejection{Code: BadInput, Message: field + " geçersiz karakter içeriyor"}
	}
	if n := utf8.RuneCountInString(text); n > limit {
		return &Rejection{Code: BadInput, Message: fmt.Sprintf("%s en fazla %d karakter olabilir, şu an %d", field, limit, n)}
	}
	return nil
}

// problems, onayı durduran hataları döner: bunlarla giden mesaj bozuk olurdu.
// Yalnızca seçilen kanalların metnine bakılır.
func (c Campaign) problems() []string {
	found := []string{} // JSON'da null değil, boş liste görünsün
	if !c.SendSMS && !c.SendEmail {
		found = append(found, "En az bir kanal seçilmeli")
	}
	if c.SendSMS {
		found = append(found, templateProblems("SMS", c.SMSBody)...)
	}
	if c.SendEmail {
		found = append(found, templateProblems("Email konusu", c.EmailSubject)...)
		found = append(found, templateProblems("Email metni", c.EmailBody)...)
	}
	return found
}

func templateProblems(field, text string) []string {
	if strings.TrimSpace(text) == "" {
		return []string{field + " boş"}
	}
	var found []string
	for _, at := range placeholder.FindAllStringIndex(text, -1) {
		name := text[at[0]:at[1]]
		if name != "{{first_name}}" && name != "{{city}}" {
			found = append(found, fmt.Sprintf("%s: bilinmeyen değişken %s", field, name))
			continue
		}
		// Ek isme göre değişir (Ayşe'ye, Alper'e), tek şablonla doğru yazılamaz.
		next, _ := utf8.DecodeRuneInString(text[at[1]:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || strings.ContainsRune("'’‘ʼ`´", next) {
			found = append(found, fmt.Sprintf("%s: %s değişkenine ek getirilemez", field, name))
		}
	}
	if rest := placeholder.ReplaceAllString(text, ""); strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		found = append(found, field+": yarım kalmış {{ veya }}")
	}
	return found
}

// warnings, pazarlamacının bilerek yapmış olabileceği farklardır; onayı durdurmaz.
func (c Campaign) warnings() []string {
	var text string
	if c.SendSMS {
		text += c.SMSBody + "\n"
	}
	if c.SendEmail {
		text += c.EmailSubject + "\n" + c.EmailBody
	}
	found := []string{}
	for _, rate := range missing(Discounts(text), Discounts(c.Brief)) {
		found = append(found, fmt.Sprintf("Metindeki %%%s indirim brief'te yok", rate))
	}
	for _, address := range missing(Links(text), Links(c.Brief)) {
		found = append(found, fmt.Sprintf("Metindeki %s linki brief'te yok", address))
	}
	if c.SendSMS && c.SendEmail {
		found = append(found, differentDiscounts(c.SMSBody, c.EmailSubject+"\n"+c.EmailBody)...)
	}
	if rule, err := audience.Parse(c.Rule); err == nil && either.MatchString(c.Brief) && !rule.SeveralCities() {
		found = append(found, `Brief'te "veya" geçiyor, ama kural koşulların hepsini birlikte arar; kitleyi kontrol edin`)
	}
	return found
}

// differentDiscounts, iki kanala da izin veren kişinin farklı indirim göreceğini söyler.
// Kanallardan birinde oran yazmıyorsa çelişki yoktur.
func differentDiscounts(sms, email string) []string {
	inSMS, inEmail := missing(Discounts(sms), nil), missing(Discounts(email), nil)
	if len(inSMS) == 0 || len(inEmail) == 0 ||
		len(missing(inSMS, inEmail)) == 0 && len(missing(inEmail, inSMS)) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("SMS'te %%%s, email'de %%%s indirim yazıyor; ikisini de alan kişiler farklı indirim görür",
		strings.Join(inSMS, " ve %"), strings.Join(inEmail, " ve %"))}
}

func Discounts(text string) []string {
	var rates []string
	for _, m := range discount.FindAllStringSubmatch(text, -1) {
		rates = append(rates, m[1]+m[2]) // ikisinden biri hep boştur
	}
	return rates
}

func Links(text string) []string {
	var found []string
	for _, l := range link.FindAllString(text, -1) {
		found = append(found, strings.TrimRight(l, ".,;:!?)\"'"))
	}
	return found
}

// missing, wanted içinde olup known içinde olmayanları birer kez döner.
func missing(wanted, known []string) []string {
	var result []string
	for _, w := range wanted {
		if !slices.Contains(known, w) && !slices.Contains(result, w) {
			result = append(result, w)
		}
	}
	return result
}

// fill, şablonu bir kişi için doldurur. Tek geçişte değiştirir; isim yanlışlıkla
// "{{city}}" olsa bile ikinci kez doldurulmaz.
func fill(template string, r recipient) string {
	name := nameless
	if r.FirstName != nil {
		name = *r.FirstName
	} else if strings.HasPrefix(strings.TrimSpace(template), "{{first_name}}") {
		name = "D" + strings.TrimPrefix(nameless, "d")
	}
	return strings.NewReplacer("{{first_name}}", name, "{{city}}", r.City).Replace(template)
}

// lengthCheck, bir alanın doldurulmuş hallerini sınırla karşılaştırır. Sınır byte değil
// karakter sayısıdır; "ş" ve emoji bir sayılır.
type lengthCheck struct {
	field   string
	limit   int
	over    int
	longest string
}

func (l *lengthCheck) add(text string) {
	n := utf8.RuneCountInString(text)
	if n > l.limit {
		l.over++
	}
	if n > utf8.RuneCountInString(l.longest) {
		l.longest = text
	}
}

func (l *lengthCheck) problem() []string {
	if l.over == 0 {
		return nil
	}
	return []string{l.summary() + ": " + l.longest}
}

// summary kişinin adını içermez; Claude'a giden düzeltme isteğinde bu kullanılır.
func (l *lengthCheck) summary() string {
	return fmt.Sprintf("%s %d kişide %d karakteri aşıyor, en uzunu %d karakter",
		l.field, l.over, l.limit, utf8.RuneCountInString(l.longest))
}
