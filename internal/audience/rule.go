// Package audience, kitle kuralını doğrular ve kişileri sayar (Karar 4). Kural güvenilmeyen
// veridir: burada tanınan alanlar dışında hiçbir şey geçmez, SQL'i bu paket kurar.
package audience

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"smart-campaign-composer/internal/city"
)

const (
	everyone = "all"
	filtered = "filtered"

	maxConditions = 10
	maxDays       = 365
	maxCount      = 100
	minAge        = 18
	maxAge        = 100
)

// Rule, doğrulanmış bir kuraldır. Yalnızca Parse ile oluşur.
type Rule struct {
	audience   string
	conditions []condition
}

// condition dört koşul tipinin ortak yüzüdür. Her tip yalnızca kendi alanlarını tanır;
// cinsiyet koşuluna yazılmış bir yaş sessizce kaybolmaz, hata verir.
type condition interface {
	validate() error
	sql(q *query) string
}

// Sayılar pointer'dır: Go eksik sayıyı 0 okur, pointer'da ise eksik olduğu görülür (nil).
type (
	cityCondition struct {
		Type   string   `json:"type"`
		Op     string   `json:"op"`
		Values []string `json:"values"`
	}
	eventCondition struct {
		Type       string `json:"type"`
		Event      string `json:"event"`
		Op         string `json:"op"`
		Count      *int   `json:"count"`
		WithinDays *int   `json:"within_days"`
	}
	ageCondition struct {
		Type string `json:"type"`
		Min  *int   `json:"min,omitempty"`
		Max  *int   `json:"max,omitempty"`
	}
	genderCondition struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
)

// MarshalJSON düzeltilmiş kuralı yazar. Veritabanına Claude'un ham cevabı değil bu girer.
func (r Rule) MarshalJSON() ([]byte, error) {
	if r.audience == "" {
		return nil, errors.New("doğrulanmamış kural kaydedilemez")
	}
	conditions := r.conditions
	if conditions == nil {
		conditions = []condition{} // null değil, boş liste
	}
	return json.Marshal(struct {
		Audience   string      `json:"audience"`
		Conditions []condition `json:"conditions"`
	}{r.audience, conditions})
}

// SeveralCities, kuralın birden çok şehri saydığını söyler. Kuralda "veya"nın tek
// karşılığı budur, diğer koşulların hepsi birlikte aranır.
func (r Rule) SeveralCities() bool {
	for _, c := range r.conditions {
		if city, ok := c.(*cityCondition); ok && len(city.Values) > 1 {
			return true
		}
	}
	return false
}

// lower sabit değerleri yerinde küçük harfe çevirir: Haiku 5.5 "not_in" yerine "Not_in"
// yazabilir. Yalnızca karşılaştırırken çevrilseydi, SQL'i kuran kod "Not_in"i tanımaz ve
// kitle tersine dönerdi. Serbest değerlere (şehir) uygulanmaz.
func lower(values ...*string) {
	for _, v := range values {
		*v = strings.ToLower(*v)
	}
}

// Parse kuralı okur ve doğrular. Koşullardaki bütün hataları birlikte döner; Claude'a
// tek seferde düzelttirebilmek için.
func Parse(raw []byte) (Rule, error) {
	var input struct {
		Audience   string            `json:"audience"`
		Conditions []json.RawMessage `json:"conditions"`
	}
	if err := decodeStrict(raw, &input); err != nil {
		return Rule{}, err
	}

	lower(&input.Audience)
	switch input.Audience {
	case everyone:
		if len(input.Conditions) > 0 {
			return Rule{}, errors.New("audience all iken koşul verilemez")
		}
		return Rule{audience: everyone}, nil
	case filtered:
		if n := len(input.Conditions); n < 1 || n > maxConditions {
			return Rule{}, fmt.Errorf("koşul sayısı %d, 1 ile %d arasında olmalı", n, maxConditions)
		}
	default:
		return Rule{}, fmt.Errorf("audience %q, all veya filtered olmalı", input.Audience)
	}

	rule := Rule{audience: filtered}
	seen := map[string]bool{}
	var problems []error
	for i, rawCondition := range input.Conditions {
		kind, c, err := parseCondition(rawCondition)
		if err == nil && kind != "event" && seen[kind] {
			err = fmt.Errorf("%s koşulu bir kez kullanılabilir", kind)
		}
		seen[kind] = true
		if err != nil {
			problems = append(problems, fmt.Errorf("%d. koşul: %w", i+1, err))
			continue
		}
		rule.conditions = append(rule.conditions, c)
	}
	if err := errors.Join(problems...); err != nil {
		return Rule{}, err
	}
	return rule, nil
}

func parseCondition(raw json.RawMessage) (kind string, c condition, err error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return "", nil, err
	}
	lower(&head.Type)
	switch head.Type {
	case "city":
		c = &cityCondition{}
	case "event":
		c = &eventCondition{}
	case "age":
		c = &ageCondition{}
	case "gender":
		c = &genderCondition{}
	default:
		return head.Type, nil, fmt.Errorf("bilinmeyen tip %q", head.Type)
	}
	if err := decodeStrict(raw, c); err != nil {
		return head.Type, nil, err
	}
	return head.Type, c, c.validate()
}

// decodeStrict tanımadığı alanı ve JSON'dan sonra gelen fazlalığı reddeder.
func decodeStrict(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("JSON okunamadı: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("JSON'dan sonra fazladan metin var")
	}
	return nil
}

func (c *cityCondition) validate() error {
	lower(&c.Type, &c.Op)
	if c.Op != "in" && c.Op != "not_in" {
		return fmt.Errorf("city için op %q, in veya not_in olmalı", c.Op)
	}
	if len(c.Values) == 0 {
		return errors.New("city için en az bir şehir gerekli")
	}
	var known []string
	for _, value := range c.Values {
		name, ok := city.Find(value)
		if !ok {
			return fmt.Errorf("bilinmeyen şehir %q", value)
		}
		if !slices.Contains(known, name) {
			known = append(known, name)
		}
	}
	c.Values = known
	return nil
}

func (c *eventCondition) validate() error {
	lower(&c.Type, &c.Event, &c.Op)
	if c.Event != "cart_add" && c.Event != "purchase" {
		return fmt.Errorf("bilinmeyen olay %q, cart_add veya purchase olmalı", c.Event)
	}
	least := 0
	switch c.Op {
	case "at_least":
		least = 1 // "en az 0" herkese uyar
	case "at_most":
	default:
		return fmt.Errorf("event için op %q, at_least veya at_most olmalı", c.Op)
	}
	return errors.Join(
		inRange("count", c.Count, least, maxCount),
		inRange("within_days", c.WithinDays, 1, maxDays),
	)
}

func (c *ageCondition) validate() error {
	lower(&c.Type)
	if c.Min == nil && c.Max == nil {
		return errors.New("age için min veya max gerekli")
	}
	var problems []error
	if c.Min != nil {
		problems = append(problems, inRange("min", c.Min, minAge, maxAge))
	}
	if c.Max != nil {
		problems = append(problems, inRange("max", c.Max, minAge, maxAge))
	}
	if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
		problems = append(problems, fmt.Errorf("min %d, max %d değerinden büyük", *c.Min, *c.Max))
	}
	return errors.Join(problems...)
}

func (c *genderCondition) validate() error {
	lower(&c.Type, &c.Value)
	if c.Value != "female" && c.Value != "male" {
		return fmt.Errorf("bilinmeyen cinsiyet %q, female veya male olmalı", c.Value)
	}
	return nil
}

func inRange(field string, value *int, from, to int) error {
	if value == nil {
		return fmt.Errorf("%s eksik", field)
	}
	if *value < from || *value > to {
		return fmt.Errorf("%s %d, %d ile %d arasında olmalı", field, *value, from, to)
	}
	return nil
}
