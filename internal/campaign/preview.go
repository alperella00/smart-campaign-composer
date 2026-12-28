package campaign

import (
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"smart-campaign-composer/internal/audience"
)

// Person, ekranın metni doldurması için yeterli olan bilgidir; telefon ve email gitmez.
type Person struct {
	FirstName *string `json:"first_name"` // null ise yerine nameless yazılır
	City      string  `json:"city"`
}

// Preview, bir kanalın metnini yazarken doldurup saymak içindir.
type Preview struct {
	// Example, ismi olan ilk alıcıdır; hiçbirinin ismi yoksa ilk alıcı, alıcı yoksa null.
	Example *Person `json:"example"`
	// Longest birkaç alıcıdır ve hangi metin yazılırsa yazılsın en uzun sonucu bunlardan
	// biri verir: metin yalnızca isim ve şehirle uzar, bu yüzden hem ismi hem şehri
	// başka birininkinden uzun olmayan alıcı hiçbir metinde en uzun çıkamaz.
	Longest []Person `json:"longest"`
}

// Previews, kanal → o kanala izni olan alıcılar. Alıcılar onaydaki sorgudan gelir.
func Previews(ctx context.Context, db queryer, rule audience.Rule, now time.Time) (map[string]Preview, error) {
	people, err := recipients(ctx, db, rule, now)
	if err != nil {
		return nil, err
	}
	sms, email := Preview{Longest: []Person{}}, Preview{Longest: []Person{}}
	for _, p := range people {
		person := Person{p.FirstName, p.City}
		if p.SMSConsent {
			sms.add(person)
		}
		if p.EmailConsent {
			email.add(person)
		}
	}
	return map[string]Preview{"sms": sms, "email": email}, nil
}

func (v *Preview) add(p Person) {
	if v.Example == nil || v.Example.FirstName == nil && p.FirstName != nil {
		v.Example = &p
	}
	if slices.ContainsFunc(v.Longest, func(other Person) bool { return other.covers(p) }) {
		return
	}
	v.Longest = append(slices.DeleteFunc(v.Longest, p.covers), p)
}

// covers: p'nin hem ismi hem şehri en az other'ınki kadar uzun.
func (p Person) covers(other Person) bool {
	return p.nameLength() >= other.nameLength() &&
		utf8.RuneCountInString(p.City) >= utf8.RuneCountInString(other.City)
}

func (p Person) nameLength() int {
	if p.FirstName == nil {
		return utf8.RuneCountInString(nameless)
	}
	return utf8.RuneCountInString(*p.FirstName)
}
