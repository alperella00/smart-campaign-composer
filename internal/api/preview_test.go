package api_test

import (
	"encoding/json"
	"slices"
	"testing"
	"unicode/utf8"

	"smart-campaign-composer/internal/campaign"
)

func (f fixture) previews(id int64) map[string]campaign.Preview {
	f.t.Helper()
	raw, err := json.Marshal(f.show(id)["previews"])
	if err != nil {
		f.t.Fatal(err)
	}
	var got map[string]campaign.Preview
	if err := json.Unmarshal(raw, &got); err != nil {
		f.t.Fatal(err)
	}
	return got
}

func names(people []campaign.Person) (list []string) {
	for _, p := range people {
		name := "(isimsiz)"
		if p.FirstName != nil {
			name = *p.FirstName
		}
		list = append(list, name+", "+p.City)
	}
	return list
}

// Listede yalnızca o kanala izni olanlar vardır; isimsiz alıcı 18 karakter sayılır.
func TestPreviewsPerChannel(t *testing.T) {
	f, _ := setup(t)
	all := f.previews(f.draft(everyone))
	expect := func(channel string, got campaign.Preview, example string, longest ...string) {
		t.Helper()
		if got.Example == nil || names([]campaign.Person{*got.Example})[0] != example {
			t.Errorf("%s örneği: %v", channel, got.Example)
		}
		if list := names(got.Longest); !slices.Equal(list, longest) {
			t.Errorf("%s: %q, beklenen %q", channel, list, longest)
		}
	}
	// Mehmet'in ismi, Can'ın şehri daha uzun. İzni olmayan Abdurrahmangazi hiç görünmez.
	expect("sms", all["sms"], "Ayşe, İzmir", "Mehmet, İzmir", "Can, Ankara")
	expect("email", all["email"], "Ayşe, İzmir", "(isimsiz), İzmir", "Can, Ankara")

	f.exec("UPDATE users SET first_name = NULL")
	expect("isimsizler", f.previews(f.draft(inIzmir))["sms"], "(isimsiz), İzmir", "(isimsiz), İzmir")
	f.exec("UPDATE users SET sms_consent = false")
	if got := f.previews(f.draft(inIzmir))["sms"]; got.Example != nil || got.Longest == nil || len(got.Longest) != 0 {
		t.Errorf("alıcısı olmayan kanal: %+v", got)
	}
}

// Metinde isim ve şehir kaç kez geçerse geçsin, birkaç kişilik liste bütün alıcılar
// arasındaki en uzun sonucu verir. Beklenen değeri Postgres bütün alıcılardan hesaplar.
func TestLongestCoversEveryTemplate(t *testing.T) {
	f, _ := setup(t)
	f.exec(`INSERT INTO cities SELECT repeat('ş', n) FROM generate_series(3, 14) AS n`)
	f.exec(`SELECT setseed(0.5)`)
	f.exec(`INSERT INTO users (first_name, email, phone, city, sms_consent, email_consent)
		SELECT CASE WHEN n % 50 > 0 THEN repeat('ğ', 28 - length - (random() * 8)::int) END, n || '@example.com', '+90 0' || n,
			repeat('ş', length), n % 3 > 0, n % 4 > 0
		FROM (SELECT n, 3 + n % 12 AS length FROM generate_series(1, 2000) AS n) AS x`)
	got := f.previews(f.draft(everyone))
	for _, channel := range []string{"sms", "email"} {
		people := got[channel].Longest
		t.Logf("%s: %d kişi", channel, len(people))
		if len(people) < 3 || len(people) > 12 {
			t.Errorf("%s: listede %d kişi var, birkaç kişi olmalıydı", channel, len(people))
		}
		for inName := range 4 {
			for inCity := range 4 {
				longest := 0
				for _, p := range people {
					name := "değerli müşterimiz"
					if p.FirstName != nil {
						name = *p.FirstName
					}
					longest = max(longest, inName*utf8.RuneCountInString(name)+inCity*utf8.RuneCountInString(p.City))
				}
				var want int
				if err := f.db.QueryRow(t.Context(), `SELECT max($1::int * char_length(coalesce(first_name, 'değerli müşterimiz')) + $2::int * char_length(city))
					FROM users WHERE CASE $3 WHEN 'sms' THEN sms_consent ELSE email_consent END`, inName, inCity, channel).Scan(&want); err != nil {
					t.Fatal(err)
				}
				if longest != want {
					t.Errorf("%s, %d isim %d şehir: listeden %d, bütün alıcılardan %d", channel, inName, inCity, longest, want)
				}
			}
		}
	}
}
