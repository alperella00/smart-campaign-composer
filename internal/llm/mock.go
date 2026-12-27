package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"smart-campaign-composer/internal/audience"
	"smart-campaign-composer/internal/city"
)

// MockNotice, mock'un çıkardığı her kuralın üstünde gösterilir.
const MockNotice = "Mock LLM yalnızca aşağıdaki filtreleri anladı, brief'inle karşılaştır."

// Mock, API key yokken Claude'un yerine geçer. Dil anlamaz, bildiği kelimeleri arar.
// Bildiğini koşula çevirir; kitleyi değiştirdiğini bilip çeviremediğinde durup sorar.
type Mock struct {
	Pause time.Duration // metnin kelimeleri arasındaki bekleme; akış ekranda görünsün diye
}

func (Mock) Name() string { return "mock" }

// Audience, Claude gibi ham metin üretir ve onu aynı kontrolden geçirir.
func (Mock) Audience(ctx context.Context, brief string) (Audience, error) {
	if err := ctx.Err(); err != nil {
		return Audience{}, err
	}
	text, err := mockAudience(brief)
	if err != nil {
		return Audience{}, err
	}
	result, err := ReadAudience(Answer{Stop: "end_turn", Text: text})
	if err == nil && result.Question == "" {
		result.Notice = MockNotice
	}
	return result, err
}

func mockAudience(brief string) (string, error) {
	r := &reading{words: split(brief)}
	// Sıra önemlidir: her adım kullandığı kelimeyi işaretler, sonrakiler ona bakmaz.
	r.readPeriods()
	r.readCities()
	r.readAge()
	r.readGender()
	r.readEvents()
	r.checkRest()

	kind := "filtered"
	if len(r.conditions) == 0 {
		if !r.everyone() {
			r.ask(`Mock LLM bu brief'ten kitle çıkaramadı. Örnekler: "İstanbul'daki kadınlar", "18-25 yaş arası", "son 30 günde sepetine ürün ekleyip alışveriş yapmayanlar".`)
		}
		kind, r.conditions = "all", []any{}
	}
	if r.question == "" {
		// Aralık dışı sayı (400 gün, 17 yaş) mock'un hatası değil, brief'in sorusudur.
		raw, err := json.Marshal(map[string]any{"audience": kind, "conditions": r.conditions})
		if err != nil {
			return "", err
		}
		if _, err := audience.Parse(raw); err != nil {
			r.ask("Brief'teki bir değer kurala uymuyor: %v", err)
		}
	}
	answer := map[string]any{"status": "ok", "question": nil, "audience": kind, "conditions": r.conditions}
	if r.question != "" {
		answer = map[string]any{"status": "needs_clarification", "question": r.question, "audience": nil, "conditions": []any{}}
	}
	raw, err := json.Marshal(answer)
	return string(raw), err
}

// word, brief'in bir parçasıdır: kelime, sayı veya noktalama.
type word struct {
	raw      string // brief'te yazdığı hali
	key      string // harf farkı giderilmiş, kesme işaretinden önceki kısım
	suffix   string // kesme işaretinden sonraki ek
	number   int    // rakamla yazılmış sayı, değilse -1
	sentence int
	used     bool // bir koşula dönüştü
}

var wordPattern = regexp.MustCompile(`%\s*\d+|\d+\s*%|(\d+|[\p{L}\p{M}]+)(?:['’‘]([\p{L}\p{M}]+))?|[,.;:!?\n–-]`)

func split(brief string) []word {
	var words []word
	sentence := 0
	for _, m := range wordPattern.FindAllStringSubmatch(brief, -1) {
		w := word{raw: m[0], key: city.Fold(m[1]), suffix: city.Fold(m[2]), number: -1, sentence: sentence}
		if m[1] == "" { // noktalama veya indirim yüzdesi
			w.key = m[0]
		}
		if n, err := strconv.Atoi(m[1]); err == nil {
			w.number = n
		}
		if strings.ContainsAny(m[0], ".;!?\n") {
			sentence++
		}
		words = append(words, w)
	}
	return words
}

type period struct {
	at, days, sentence int
	past, used         bool // past: "son 3 gün!" değil "son 3 günde"
}

// event'in alanları kuraldaki sırayla yazılır.
type event struct {
	Type       string `json:"type"`
	Event      string `json:"event"`
	Op         string `json:"op"`
	Count      int    `json:"count"`
	WithinDays int    `json:"within_days"`
}

type reading struct {
	words      []word
	periods    []period
	cities     map[int]bool // şehir olan kelimelerin sırası
	conditions []any
	question   string
}

// ask ilk soruyu tutar; pazarlamacı brief'i düzeltince varsa sıradakini görür.
func (r *reading) ask(format string, args ...any) {
	if r.question == "" {
		r.question = fmt.Sprintf(format, args...)
	}
}

func (r *reading) unclear(w word) {
	r.ask(`Mock LLM "%s" ifadesini kurala çeviremiyor. Bunu şehir, yaş, cinsiyet, sepet veya alışveriş koşulu olarak yazın, örneğin "son 30 günde en az 3 alışveriş yapanlar".`, w.raw)
}

// at, brief'in dışına taşınca boş kelime döner.
func (r *reading) at(i int) word {
	if i < 0 || i >= len(r.words) {
		return word{number: -1, sentence: -1}
	}
	return r.words[i]
}

func (r *reading) use(from, to int) {
	for i := max(from, 0); i <= to && i < len(r.words); i++ {
		r.words[i].used = true
	}
}

// ---- Süre: "son 30 günde", "son bir ayda", "90 gündür"

var (
	unitPattern = regexp.MustCompile(`^(gun|hafta|ay|yil|sene)(d[ae](ki)?|d[iu]r|l[iu]k|[iu]n)?$`)
	unitDays    = map[string]int{"gun": 1, "hafta": 7, "ay": 30, "yil": 365, "sene": 365}
	numberWords = map[string]int{"bir": 1, "iki": 2, "uc": 3, "dort": 4, "bes": 5, "alti": 6, "yedi": 7, "sekiz": 8,
		"dokuz": 9, "on": 10, "yirmi": 20, "otuz": 30, "kirk": 40, "elli": 50, "altmis": 60, "doksan": 90}
)

func (w word) count() (int, bool) {
	if w.number >= 0 {
		return w.number, true
	}
	n, ok := numberWords[w.key]
	return n, ok
}

func (r *reading) readPeriods() {
	for i, w := range r.words {
		unit := unitPattern.FindStringSubmatch(r.at(i + 1).key)
		n, ok := w.count()
		if unit == nil || !ok {
			continue
		}
		// "on beş gündür" 5, "1,5 aydır" 5 ay okunmasın.
		_, compound := r.at(i - 1).count()
		if (r.at(i-1).key == "," || r.at(i-1).key == ".") && r.at(i-2).number >= 0 {
			compound = true
		}
		if compound {
			r.ask(`Mock LLM süreyi anlayamadı. Tam sayıyla ve rakamla yazın, örneğin "son 45 günde".`)
			continue
		}
		// "7 gün geçerli" indirimin süresidir; geçmişi anlatan "son" veya "-dır" aranır.
		last := r.at(i-1).key == "son"
		if !last && !strings.HasPrefix(unit[2], "di") && !strings.HasPrefix(unit[2], "du") {
			continue
		}
		// Çok büyük sayı taşmasın; 365'in üstünü zaten kural reddeder.
		r.periods = append(r.periods, period{at: i, days: min(n, 10_000) * unitDays[unit[1]], sentence: w.sentence,
			past: unit[2] != "" || r.at(i+2).key == "icinde" || r.at(i+2).key == "boyunca"})
		r.use(i, i+1)
		if last {
			r.use(i-1, i-1)
		}
	}
}

// ---- Şehir

var (
	// Kesme işareti unutulmuş ekler: "istanbuldaki", "ankaralılar".
	citySuffix = regexp.MustCompile(`^(.+?)([dt][ae](n|ki(l[ae]r([aei]|in)?)?)?|l[iu](l[ae]r([aei]|in)?)?)$`)
	except     = regexp.MustCompile(`^(haric|harici|haricinde(ki.*)?|disi|disinda(ki.*)?)$`)
	placeLike  = regexp.MustCompile(`^n?[dt][ae]ki`)
	placeOnly  = regexp.MustCompile(`^n?[dt][ae]$`)
	living     = regexp.MustCompile(`^(yasayan|oturan|olan|bulunan)`)
	// "İstanbul'daki", "İstanbul'da", "İstanbullular"; "Ankara'dan" ve "Ankara'yı" değil.
	placed = regexp.MustCompile(`^([dt][ae](ki.*)?|l[iu](l[ae]r.*)?)$`)
	// Kesme işaretsiz yazılan yer: "antepte yaşayan".
	bareUnknown = regexp.MustCompile(`.[dt][ae]$`)
	residing    = regexp.MustCompile(`^(yasayan|oturan)`)
)

// cityOf kelimenin tamamına bakar: "avantajlı" Van, "unutulmuş" Muş değildir.
func cityOf(w word) (string, bool) {
	if name, ok := city.Find(w.key); ok || w.suffix != "" {
		return name, ok
	}
	if m := citySuffix.FindStringSubmatch(w.key); m != nil {
		return city.Find(m[1])
	}
	return "", false
}

// joiner, i'den geriye doğru bakınca şehirleri bağlayan kelimenin nerede başladığını söyler.
func (r *reading) joiner(i int) (start int, ok bool) {
	switch r.at(i).key {
	case "ve", "veya", "yada", "ile", ",":
		return i, true
	case "da":
		return i - 1, r.at(i-1).key == "ya"
	}
	return i, false
}

func (r *reading) readCities() {
	r.cities = map[int]bool{}
	names := map[int]string{}
	for i, w := range r.words {
		if name, ok := cityOf(w); ok {
			names[i], r.cities[i] = name, true
			r.use(i, i)
		} else if next := r.at(i + 1).key; w.number < 0 && (placeLike.MatchString(w.suffix) ||
			placeOnly.MatchString(w.suffix) && living.MatchString(next) ||
			w.suffix == "" && bareUnknown.MatchString(w.key) && residing.MatchString(next)) {
			// Tanınmayan yer atlansaydı kitle bütün Türkiye'ye genişlerdi.
			r.ask(`"%s" tanınan 81 il arasında yok. İlin tam adını yazın, örneğin "Gaziantep'teki".`, w.raw)
		}
	}

	excluded := map[int]bool{}
	for i, w := range r.words {
		if !except.MatchString(w.key) {
			continue
		}
		if !r.cities[i-1] {
			r.ask(`"%s" yalnızca hemen önündeki şehirlerle kullanılabilir, örneğin "Ankara hariç".`, w.raw)
			continue
		}
		r.use(i, i)
		excluded[i-1] = true
		// "İstanbul ve Ankara hariç": ekli şehirde durulur, çünkü "İstanbul'da, Ankara
		// hariç" İstanbul'u dışarıda bırakmak demek değildir.
		for first := i - 1; ; {
			start, ok := r.joiner(first - 1)
			if !ok || !r.cities[start-1] || !bare(r.at(start-1)) {
				break
			}
			first = start - 1
			excluded[first] = true
		}
	}

	everyone := r.everyone()
	var in, out []string
	for i := range r.words {
		if !r.cities[i] {
			continue
		}
		list := &in
		if excluded[i] {
			list = &out
		}
		// "Tüm müşterilere Rize çayında %20": şehir ürünün adı olabilir. Sormadan yalnızca
		// Rize seçilseydi kampanya herkes yerine küçük bir gruba giderdi.
		if !excluded[i] && everyone && !r.isPlace(i) {
			r.ask(`Brief hem herkesi hem "%s" şehrini içeriyor. Yalnızca bu şehre gidecekse "Tüm %s müşterilerine", bu şehre gitmeyecekse "%s hariç herkese" yazın. Şehir kitleyle ilgili değilse adını çıkarın.`, names[i], names[i], names[i])
		}
		if !slices.Contains(*list, names[i]) {
			*list = append(*list, names[i])
		}
	}
	switch {
	case len(in) > 0 && len(out) > 0:
		r.ask(`Brief hem seçilen hem hariç tutulan şehir içeriyor. Yalnızca birini yazın, örneğin "%s hariç" veya "%s'daki kullanıcılar".`, out[0], in[0])
	case len(in) > 0:
		r.conditions = append(r.conditions, map[string]any{"type": "city", "op": "in", "values": in})
	case len(out) > 0:
		r.conditions = append(r.conditions, map[string]any{"type": "city", "op": "not_in", "values": out})
	}
}

// isPlace, şehrin kişilerin yeri olarak yazılıp yazılmadığını söyler: "İstanbul'daki",
// "İstanbullular", "İstanbul müşterileri", "İstanbul ve Ankara'daki".
func (r *reading) isPlace(i int) bool {
	w := r.at(i)
	suffix := w.suffix
	if !bare(w) && suffix == "" {
		suffix = citySuffix.FindStringSubmatch(w.key)[2]
	}
	if suffix != "" {
		return placed.MatchString(suffix)
	}
	if r.isPeople(i + 1) {
		return true
	}
	// Eksiz şehir, bağlandığı sonraki şehrin ekini paylaşır.
	next := i + 2
	if r.at(i+1).key == "ya" && r.at(i+2).key == "da" {
		next++
	}
	_, ok := r.joiner(next - 1)
	return ok && r.cities[next] && r.isPlace(next)
}

func bare(w word) bool {
	_, ok := city.Find(w.key)
	return ok && w.suffix == ""
}

// ---- Yaş ve cinsiyet

var (
	agePattern   = regexp.MustCompile(`^yas(i|ta.*|in|ini|inin|inda.*|indan|lar.*)?$`)
	older        = regexp.MustCompile(`^(ustu|uzeri|buyuk)`)
	younger      = regexp.MustCompile(`^(alti|kucuk)`)
	youngPeople  = regexp.MustCompile(`^gencler`)
	peopleNouns  = regexp.MustCompile(`^(kullanici|musteri|kisi|uye|alici)`)
	otherPeople  = regexp.MustCompile(`^(abone|ogrenci|calisan|ziyaretci|takipci)`)
	womenOrMen   = regexp.MustCompile(`^(kadin|bayan|erkek)(l[ae]r.*)?$`)
	genderValues = map[string]string{"kadin": "female", "bayan": "female", "erkek": "male"}
)

// Sözlükteki "gençler" ile aynı olmalı; test ikisini karşılaştırır.
const youngMin, youngMax = 18, 25

func (r *reading) readAge() {
	var lowest, highest *int
	repeated := false
	set := func(bound **int, n int) {
		repeated = repeated || *bound != nil
		*bound = &n
	}
	for i, w := range r.words {
		if r.isRange(i) && !agePattern.MatchString(r.at(i+1).key) && (strings.HasPrefix(r.at(i+1).key, "aras") || r.isPeople(i+1)) {
			r.ask(`"%d-%d" yaş mı? Öyleyse "%d-%d yaş arası" yazın.`, r.at(i-2).number, w.number, r.at(i-2).number, w.number)
		}
		if !agePattern.MatchString(w.key) || strings.HasPrefix(r.at(i+1).key, "gunu") {
			continue
		}
		n := r.at(i - 1).number
		if n < 0 {
			r.ask(`Mock LLM yaşı anlayamadı. "18-25 yaş" veya "50 yaş üstü" gibi yazın.`)
			continue
		}
		from, to := i-1, i
		next := i + 1
		// "25 yaş altı" 25'i içerir (talimattaki gibi), "25 yaşından küçük" içermez.
		inclusive := !slices.Contains([]string{"yasindan", "yasin", "yasinin"}, w.key)
		if key := r.at(next).key; key == "ve" || key == "veya" {
			next, inclusive = next+1, true
		}
		switch {
		case r.isRange(i - 1):
			from = i - 3
			set(&lowest, r.at(from).number)
			set(&highest, n)
		case older.MatchString(r.at(next).key):
			if to = next; !inclusive {
				n++
			}
			set(&lowest, n)
		case younger.MatchString(r.at(next).key):
			if to = next; !inclusive {
				n--
			}
			set(&highest, n)
		case r.at(i-3).key == "en" && r.at(i-2).key == "az":
			from = i - 3
			set(&lowest, n)
		case r.at(i-3).key == "en" && (r.at(i-2).key == "fazla" || r.at(i-2).key == "cok"):
			from = i - 3
			set(&highest, n)
		case strings.HasPrefix(w.key, "yasindaki"):
			set(&lowest, n)
			set(&highest, n)
		default:
			r.ask(`Mock LLM "%d %s" ifadesini anlayamadı. "18-25 yaş" veya "50 yaş üstü" gibi yazın.`, n, w.raw)
		}
		r.use(from, to)
	}
	if repeated {
		r.ask(`Brief birden çok yaş aralığı içeriyor. Tek aralık yazın, örneğin "18-25 yaş".`)
	}
	if lowest == nil && highest == nil && r.mentionsYoungPeople() {
		set(&lowest, youngMin)
		set(&highest, youngMax)
	}
	if lowest != nil || highest != nil {
		r.conditions = append(r.conditions, map[string]any{"type": "age", "min": lowest, "max": highest})
	}
}

// isRange, i'deki sayının "18-25" gibi bir aralığın sonu olup olmadığını söyler.
func (r *reading) isRange(i int) bool {
	return r.at(i).number >= 0 && r.at(i-2).number >= 0 && slices.Contains([]string{"-", "–", "ile", "ila", "ve"}, r.at(i-1).key)
}

func (r *reading) isPeople(i int) bool {
	key := r.at(i).key
	return peopleNouns.MatchString(key) || otherPeople.MatchString(key) || womenOrMen.MatchString(key)
}

// mentionsYoungPeople: "genç bir dil" üsluptur, kitle değildir.
func (r *reading) mentionsYoungPeople() bool {
	for i, w := range r.words {
		if youngPeople.MatchString(w.key) || w.key == "genc" && r.isPeople(i+1) {
			return true
		}
	}
	return false
}

func (r *reading) readGender() {
	found := ""
	for i, w := range r.words {
		m := womenOrMen.FindStringSubmatch(w.key)
		if m == nil {
			continue
		}
		// Kitle sayılması için "kadınlar", "kadın müşteriler" veya "kadın ve erkekler"
		// gerekir. "Kadın ayakkabısı" ürün, "Kadınlar Günü" gündür.
		next := r.at(i + 1).key
		_, joined := r.joiner(i + 1)
		joined = joined && womenOrMen.MatchString(r.at(i+2).key)
		if strings.HasPrefix(next, "gunu") || m[2] == "" && !r.isPeople(i+1) && !joined {
			continue
		}
		value := genderValues[m[1]]
		if found != "" && found != value {
			r.ask(`Brief hem kadınları hem erkekleri içeriyor. İkisine de gidecekse cinsiyet yazmayın.`)
		}
		found = value
	}
	if found != "" {
		r.conditions = append(r.conditions, map[string]any{"type": "gender", "value": found})
	}
}

// ---- Sepet ve alışveriş

const plural = `(l[ae]r([aei]|[iu]n|d[ae]n?)?)?$`

var (
	purchaseNoun = regexp.MustCompile(`^(alisveris|siparis)(i|leri|ini)?$`)
	didVerb      = regexp.MustCompile(`^(yap|al|ver|et|ed|ol|ekle|birak|tamamla|bitir|unut|bekle|kal)(y?[ae]n|y?[iu]p|m[iu]s|[dt][iu]kt[ae]n|[dt][iu]gi)` + plural)
	didNotVerb   = regexp.MustCompile(`^(yap|al|ver|et|ol|ekle|birak|tamamla|bitir|unut)m[ae](y[ae]n|yip|m[iu]s|d[ae]n)` + plural)
	times        = regexp.MustCompile(`^(kez|kere|defa)$`)
	vagueAmount  = regexp.MustCompile(`^(cok|az|fazla|tl|lira|uzeri|ustu)$`)
)

func verb(w word) (stem string, negative, ok bool) {
	if m := didNotVerb.FindStringSubmatch(w.key); m != nil {
		return m[1], true, true
	}
	if m := didVerb.FindStringSubmatch(w.key); m != nil {
		return m[1], false, true
	}
	return "", false, false
}

// findVerb, isimden sonraki birkaç kelimede ona ait fiili arar.
// Fiil bulunur ama isme uymazsa at doludur, ok false'tur.
func (r *reading) findVerb(i int, stems ...string) (at int, stem string, negative, ok bool) {
	for j := i + 1; j <= i+5 && r.at(j).sentence == r.at(i).sentence && r.at(j).key != ","; j++ {
		if stem, negative, ok := verb(r.at(j)); ok {
			return j, stem, negative, slices.Contains(stems, stem)
		}
	}
	return 0, "", false, false
}

func (r *reading) readEvents() {
	for i, w := range r.words {
		switch {
		case purchaseNoun.MatchString(w.key):
			at, _, negative, ok := r.findVerb(i, "yap", "ver", "et", "ed", "ol", "tamamla", "bitir")
			if ok {
				r.addEvent("purchase", i, at, negative)
			} else if at > 0 { // "alışverişini yarıda bırakan"
				r.unclear(w)
			}
		case w.key == "satin":
			if at, _, negative, ok := r.findVerb(i, "al"); ok && at == i+1 {
				r.addEvent("purchase", i, at, negative)
			}
		case strings.HasPrefix(w.key, "sepet"):
			at, stem, negative, ok := r.findVerb(i, "ekle", "birak", "unut", "ed", "et", "ol", "bekle", "kal")
			switch {
			case !ok:
				// "Sepetindeki ürünlere %30": kitle değil, teklif.
			case stem == "ekle":
				r.addEvent("cart_add", i, at, negative)
				// "sepete ekleyip almayan", "ekleyip henüz almayan"
				for j := at + 1; j <= at+2; j++ {
					if stem, negative, ok := verb(r.at(j)); ok && stem == "al" && negative && !r.at(j).used && r.at(j-1).key != "satin" {
						r.addEvent("purchase", j, j, true)
					}
				}
			case stem == "bekle" || stem == "kal":
				// "Sepetinde ürün bekleyen": ne zamandan beri ve alışveriş yaptı mı, belli değil.
				r.ask(`Mock LLM "%s ... %s" ifadesini kurala çeviremiyor. Süresiyle yazın, örneğin "son 30 günde sepetini bırakanlar".`, w.raw, r.at(at).raw)
			case !negative && (stem == "birak" || stem == "unut" || r.at(at-1).key == "terk"):
				r.addEvent("cart_add", i, at, false)
				r.addEvent("purchase", at, at, true)
			default:
				r.unclear(w)
			}
		}
	}
}

// addEvent, noun ile verb arasındaki ve hemen öncesindeki sayıyı ve süreyi bulup koşulu yazar.
func (r *reading) addEvent(name string, noun, verbAt int, negative bool) {
	e := event{Type: "event", Event: name, Op: "at_least", Count: 1}
	if negative {
		e.Op, e.Count = "at_most", 0
	}

	first := noun
	for first > 0 && first > noun-4 {
		w := r.at(first - 1)
		_, _, isVerb := verb(w)
		if w.used || isVerb || w.sentence != r.at(noun).sentence || w.key == "," {
			break
		}
		first--
	}
	for j := first; j < verbAt; j++ {
		w := r.at(j)
		if w.used {
			continue
		}
		limit := ""
		if r.at(j).key == "en" {
			limit = map[string]string{"az": "at_least", "fazla": "at_most", "cok": "at_most"}[r.at(j+1).key]
		}
		if n, ok := r.at(j + 2).count(); ok && limit != "" && j+2 < verbAt && !negative {
			e.Op, e.Count = limit, n
			r.use(j, j+2)
			continue
		}
		// "3 alışveriş yapan", "iki kez", "3'ten fazla", "500 TL üzeri", "çok alışveriş yapan"
		_, isNumber := w.count()
		article := w.key == "bir" && !times.MatchString(r.at(j+1).key) // "bir alışveriş", "bir kez" değil
		if isNumber && !article || vagueAmount.MatchString(w.key) {
			r.ask(`Mock LLM "%s" miktarını anlayamadı. "en az 3 alışveriş yapan" veya "en fazla 2 alışveriş yapan" gibi yazın.`, w.raw)
		}
	}
	r.use(noun, verbAt)

	nearest := -1
	for i, p := range r.periods {
		if p.sentence == r.at(noun).sentence && p.at < verbAt {
			e.WithinDays = p.days
			nearest = i
		}
	}
	if nearest >= 0 {
		r.periods[nearest].used = true
	}
	if e.WithinDays == 0 {
		r.ask(`Sepet ve alışveriş koşulu için süre gerekiyor. Hangi süreye bakılsın? Örneğin "son 30 günde alışveriş yapanlar".`)
	}
	if !slices.Contains(r.conditions, any(e)) {
		r.conditions = append(r.conditions, e)
	}
}

// ---- Çevrilemeyen ama kitleyi değiştiren kelimeler

var (
	risky = regexp.MustCompile(`^(vip|sadik|harcama|harcayan|degil|zamanlarda|sik|sikca|siklikla|cikararak|cikarip)(l[ae]r.*)?$`)
	// "oturmayan", "uğramayan": listeyle sayılamaz, olumsuz her tanım kitleyi değiştirebilir.
	negated = regexp.MustCompile(`.m[ae](y[ae]n|m[iu]s)` + plural)
	// "Ankara'dakilere gönderme", "mesajı almasınlar", "dahil etmeyin"
	doNotSend = regexp.MustCompile(`^(gonder|gonderil|yolla|yollan|ilet|git|al|dahil)m[ae](s[iu]n(l[ae]r)?|y[iu]n(iz)?|y[ae]lim)?$`)
	excluding = regexp.MustCompile(`^(et|edil|ol)m[ae]`)
	// "antepteki kadınlar", "sitedekiler"
	unknownGroup = regexp.MustCompile(`.[dt][ae]ki(l[ae]r.*)?$`)
)

func (r *reading) checkRest() {
	for _, p := range r.periods {
		if p.past && !p.used { // "son 7 günde üye olan"
			r.ask(`Mock LLM "%s %s" süresinin hangi koşula ait olduğunu anlayamadı. Süre yalnızca sepet ve alışverişle kullanılabilir, örneğin "son 30 günde alışveriş yapanlar".`, r.at(p.at).raw, r.at(p.at+1).raw)
		}
	}
	for i, w := range r.words {
		if w.used {
			continue
		}
		start, joins := r.joiner(i)
		switch {
		case joins && (w.key == "veya" || w.key == "yada" || w.key == "da"):
			if !r.cities[start-1] || !r.cities[i+1] {
				r.ask(`"veya" yalnızca şehirler arasında kullanılabilir, örneğin "İstanbul veya Ankara". Diğer koşulların hepsi birlikte aranır.`)
			}
		case didNotVerb.MatchString(w.key), negated.MatchString(w.key), doNotSend.MatchString(w.key):
			r.unclear(w)
		case w.key == "dahil" && excluding.MatchString(r.at(i+1).key):
			r.unclear(w)
		case w.key == "olmasin" && (r.cities[i-1] || r.isPeople(i-1)): // "Ankara olmasın"
			r.unclear(w)
		case unknownGroup.MatchString(w.key):
			next := r.at(i + 1).key
			// "Sepetindeki ürünler" kitle değildir, "antepteki kadınlar" kitledir.
			if m := unknownGroup.FindStringSubmatch(w.key); m[1] != "" || r.isPeople(i+1) || strings.HasPrefix(next, "herkes") || next == "tum" || next == "butun" {
				r.unclear(w)
			}
		case risky.MatchString(w.key) && !strings.ContainsRune(strings.ToLowerSpecial(unicode.TurkishCase, w.raw), 'ş'): // "şık" değil "sık"
			r.unclear(w)
		}
	}
}

// everyone: yalnızca açıkça yazıldıysa herkes seçilir. "Tüm öğrenciler" herkes değildir.
func (r *reading) everyone() bool {
	for i, w := range r.words {
		if strings.HasPrefix(w.key, "herkes") || (w.key == "tum" || w.key == "butun") && peopleNouns.MatchString(r.at(i+1).key) {
			return true
		}
	}
	return false
}
