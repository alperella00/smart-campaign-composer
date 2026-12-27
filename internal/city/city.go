// Package city, tanıdığımız 81 ili tutar. Sahte veri ve kitle kuralı aynı listeyi kullanır.
package city

import (
	_ "embed"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Nüfus: TÜİK, ADNKS 2025. Kaynağın ayrıntısı Karar 13'te.
//
//go:embed cities.csv
var raw string

type City struct {
	Name       string
	Population int
}

// All, illeri nüfusu çoktan aza sıralı döner.
func All() []City {
	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil {
		panic(fmt.Sprintf("cities.csv okunamadı: %v", err)) // dosya derlemede gömülü
	}
	cities := make([]City, 0, len(rows))
	for _, row := range rows {
		population, err := strconv.Atoi(row[1])
		if err != nil {
			panic(fmt.Sprintf("cities.csv: %s nüfusu sayı değil: %v", row[0], err))
		}
		cities = append(cities, City{Name: row[0], Population: population})
	}
	return cities
}

var byKey = func() map[string]string {
	names := make(map[string]string)
	for _, c := range All() {
		names[Fold(c.Name)] = c.Name
	}
	return names
}()

// Find, "istanbul" veya "ISTANBUL" gibi yazımları listedeki ada çevirir. Tahmin etmez:
// eşleşme yoksa false döner.
func Find(name string) (string, bool) {
	found, ok := byKey[Fold(name)]
	return found, ok
}

var plain = strings.NewReplacer("ı", "i", "ş", "s", "ğ", "g", "ü", "u", "ö", "o", "ç", "c", "â", "a")

// Fold büyük/küçük harf ve Türkçe karakter farkını siler. Go'da "İ" küçülünce "i" ve ayrı
// bir nokta işareti olabilir; bu tür işaretleri de atarız.
func Fold(name string) string {
	withoutMarks := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(name))
	return plain.Replace(withoutMarks)
}
