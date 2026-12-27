// Package city, tanıdığımız 81 ili tutar. Sahte veri ve kitle kuralı aynı listeyi kullanır.
package city

import (
	_ "embed"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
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
