package seed

import "math/rand/v2"

// Her listede "değerli müşterimiz"den (18 karakter) uzun bir isim vardır; karakter
// sınırını gerçekten zorlar (Karar 8).
var (
	femaleNames = []string{
		"Ayşe", "Fatma", "Zeynep", "Elif", "Emine", "Merve", "Büşra", "Esra", "Hatice", "Özlem",
		"Gül", "Şule", "Çiğdem", "Tuğba", "İrem", "Selin", "Derya", "Ebru", "Ece", "Nazlı",
		"Sevgi", "Yasemin", "Aslı", "Ayşe Nur", "Fatma Zehra", "Hatice Kübra", "Ümmügülsüm", "Rabia", "Melike", "Zeynep Nurefşan",
		"Fatma Zehra Nurbanu",
	}
	maleNames = []string{
		"Mehmet", "Mustafa", "Ahmet", "Ali", "Hüseyin", "Hasan", "İbrahim", "Ömer", "Murat", "Emre",
		"Can", "Burak", "Oğuz", "Çağrı", "Şükrü", "Uğur", "Kemal", "Erdal", "Yusuf", "Efe",
		"Serkan", "Tolga", "Gökhan", "Mehmet Ali", "Ali Rıza", "Muhammed Emin", "Abdurrahman", "Halil İbrahim", "Işık", "Barış",
		"Muhammed Abdurrahman",
	}
)

func pickName(r *rand.Rand, gender string) string {
	names := femaleNames
	if gender == "male" || gender == "" && r.IntN(2) == 0 {
		names = maleNames
	}
	return names[r.IntN(len(names))]
}
