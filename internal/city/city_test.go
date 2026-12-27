package city_test

import (
	"strings"
	"testing"
	"unicode"

	"smart-campaign-composer/internal/city"
)

func TestFindIgnoresCaseAndTurkishLetters(t *testing.T) {
	ascii := strings.NewReplacer("İ", "I", "ı", "i", "Ş", "S", "ş", "s", "Ğ", "G", "ğ", "g", "Ü", "U", "ü", "u", "Ö", "O", "ö", "o", "Ç", "C", "ç", "c")
	all := city.All()
	if len(all) != 81 {
		t.Fatalf("il sayısı = %d", len(all))
	}
	for _, c := range all {
		for _, written := range []string{
			c.Name, " " + c.Name + " ", ascii.Replace(c.Name),
			strings.ToUpper(c.Name), strings.ToLower(c.Name), strings.ToUpper(ascii.Replace(c.Name)),
			strings.ToUpperSpecial(unicode.TurkishCase, c.Name), strings.ToLowerSpecial(unicode.TurkishCase, c.Name),
		} {
			if got, ok := city.Find(written); !ok || got != c.Name {
				t.Errorf("Find(%q) = %q, %v; beklenen %q", written, got, ok, c.Name)
			}
		}
	}
	for _, unknown := range []string{"", "Atlantis", "İstanbullu", "Van Gölü"} {
		if got, ok := city.Find(unknown); ok {
			t.Errorf("Find(%q) = %q, eşleşmemeliydi", unknown, got)
		}
	}
}
