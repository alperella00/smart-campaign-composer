package seed

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"smart-campaign-composer/internal/city"
)

const (
	userCount = 5000
	// Aynı sayıyla başlayan üreteç hep aynı sırayı verir; her kurulumda aynı kişiler çıkar.
	randomSeed = 13
	day        = 24 * time.Hour
)

// person, saatten bağımsız üretilir: yaş ve "kurulumdan ne kadar önce" bilgisi taşır.
// Gerçek tarihler kayıt sırasında hesaplanır.
type person struct {
	firstName     *string // nil: bilinmiyor
	email, phone  string
	city          string
	gender        *string
	age           *int
	sinceBirthday int // son doğum gününden bu yana geçen gün
	smsConsent    bool
	emailConsent  bool
	events        []event
}

type event struct {
	kind string
	ago  time.Duration
}

const (
	cartAdd  = "cart_add"
	purchase = "purchase"
)

// share, bir değerin toplam içindeki ağırlığıdır.
type share[T any] struct {
	value  T
	weight int
}

type consent struct{ sms, email bool }

// people bütün kişileri üretir. Her özellik ayrı ayrı karıştırılıp dağıtıldığı için
// birbirinden bağımsızdır; oranlar Karar 13'tedir.
func people() []person {
	r := rand.New(rand.NewPCG(randomSeed, randomSeed))

	var cityShares []share[string]
	for _, c := range city.All() {
		cityShares = append(cityShares, share[string]{c.Name, c.Population})
	}
	cities := deal(r, cityShares)
	consents := deal(r, []share[consent]{
		{consent{true, true}, 55}, {consent{true, false}, 15}, {consent{false, true}, 20}, {consent{false, false}, 10},
	})
	genders := deal(r, []share[string]{{"female", 47}, {"male", 47}, {"", 6}})
	named := deal(r, []share[bool]{{true, 98}, {false, 2}})
	// %5'in doğum tarihi yok; kalan %95 kendi içinde 20/50/30 bölünür.
	ages := deal(r, []share[[2]int]{{[2]int{18, 25}, 190}, {[2]int{26, 49}, 475}, {[2]int{50, 75}, 285}, {[2]int{}, 50}})
	shopping := deal(r, []share[func(*rand.Rand) []event]{
		{abandonedNeverBought, 10}, {abandonedBoughtBefore, 10}, {bought, 25}, {frequent, 10}, {lapsed, 20}, {longLapsed, 5}, {noEvents, 20},
	})

	all := make([]person, userCount)
	for i := range all {
		p := person{
			email:        fmt.Sprintf("kullanici%04d@example.com", i+1),
			phone:        fmt.Sprintf("+90000%07d", i+1),
			city:         cities[i],
			smsConsent:   consents[i].sms,
			emailConsent: consents[i].email,
			events:       shopping[i](r),
		}
		if genders[i] != "" {
			p.gender = &genders[i]
		}
		if named[i] {
			name := pickName(r, genders[i])
			p.firstName = &name
		}
		if from, to := ages[i][0], ages[i][1]; to > 0 {
			age := from + r.IntN(to-from+1)
			p.age = &age
			p.sinceBirthday = r.IntN(365)
		}
		all[i] = p
	}
	return all
}

// deal, userCount kişiyi ağırlıklara göre bölüp karıştırır. Küsuratı en büyük olanlar
// birer kişi fazla alır, böylece toplam tam tutar.
func deal[T any](r *rand.Rand, shares []share[T]) []T {
	total := 0
	for _, s := range shares {
		total += s.weight
	}
	counts, order := make([]int, len(shares)), make([]int, len(shares))
	left := userCount
	for i, s := range shares {
		counts[i], order[i] = userCount*s.weight/total, i
		left -= counts[i]
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(userCount*shares[b].weight%total, userCount*shares[a].weight%total)
	})
	for _, i := range order[:left] {
		counts[i]++
	}

	dealt := make([]T, 0, userCount)
	for i, s := range shares {
		for range counts[i] {
			dealt = append(dealt, s.value)
		}
	}
	r.Shuffle(len(dealt), func(i, j int) { dealt[i], dealt[j] = dealt[j], dealt[i] })
	return dealt
}

// Alışveriş grupları. Oranlar kurulum günü içindir; günler geçtikçe olaylar 30 veya 90
// günlük pencereden çıkar ve kişiler grup değiştirir (Karar 13, Sınır).

func abandonedNeverBought(r *rand.Rand) []event {
	return repeat(r, cartAdd, 1+r.IntN(3), time.Hour, 30*day-time.Hour)
}

func abandonedBoughtBefore(r *rand.Rand) []event {
	return append(abandonedNeverBought(r), repeat(r, purchase, 1+r.IntN(2), 31*day, 180*day)...)
}

// bought, son 30 günde sepete ekleyip almış kişidir. Üçte biri sonra yine sepete
// eklemiştir: sepeti dolu ama alışverişi de var, bu yüzden "almayan" sayılmaz.
func bought(r *rand.Rand) []event {
	events := order(r, 5*day, 27*day)
	if r.IntN(3) == 0 {
		events = append(events, repeat(r, cartAdd, 1, time.Hour, 4*day)...)
	}
	return events
}

// frequent, 90 günde en az 3 kez alır ve en az biri son 30 gündedir.
func frequent(r *rand.Rand) []event {
	events := order(r, time.Hour, 27*day)
	for range 2 + r.IntN(4) {
		events = append(events, order(r, time.Hour, 87*day)...)
	}
	return events
}

func lapsed(r *rand.Rand) []event     { return order(r, 31*day, 177*day) }
func longLapsed(r *rand.Rand) []event { return order(r, 181*day, 362*day) }
func noEvents(*rand.Rand) []event     { return nil }

// order bir alışveriş ve ondan 1-48 saat önceki sepete eklemedir.
func order(r *rand.Rand, from, to time.Duration) []event {
	bought := between(r, from, to)
	return []event{{purchase, bought}, {cartAdd, bought + between(r, time.Hour, 2*day)}}
}

func repeat(r *rand.Rand, kind string, times int, from, to time.Duration) []event {
	events := make([]event, times)
	for i := range events {
		events[i] = event{kind, between(r, from, to)}
	}
	return events
}

func between(r *rand.Rand, from, to time.Duration) time.Duration {
	return (from + time.Duration(r.Int64N(int64(to-from)))).Truncate(time.Second)
}
