# Plan

**Şu an buradayız:** Kararlar tamam (`DECISIONS.md`). Adım 1 (iskelet) ve Adım 2 (tablolar ve sahte kullanıcılar) bitti. Sıradaki iş: Adım 3, kitle kuralı.

Kutu, ancak testin gerçek çıktısı görülünce işaretlenir.

## Adımlar

### 1. İskelet
Postgres, hazırlık adımı, `api`, iki `worker`, mock provider ve `make test`.
- [x] `.env` olmadan `docker compose up` ile hepsi açılır, sağlık kontrolü geçer
- [x] Mock'un kullanıcısı `composer` veritabanına, uygulamanın kullanıcısı `mock_provider`'a bağlanamaz
- [x] Postgres kapanınca servisler çökmez, artan aralıklarla dener ve geri gelince toparlanır
- [x] `make test` yalnızca Docker ile çalışır

### 2. Tablolar ve sahte kullanıcılar
5.000 kişi (Karar 13, alanlar Karar 4'te), sepet ve alışveriş olayları, farklı kanal izinleri.
- [x] Aynı anda başlayan 10 hazırlık her dosyayı bir kez uygular, kilit açık kalmaz
- [x] Bozuk dosyadan yarım tablo kalmaz; dosya düzeltilince kaldığı yerden devam eder
- [x] Uygulanmış dosya değişir, silinir veya araya dosya eklenirse hazırlık dosyanın adıyla durur; dosya listesi boşsa da durur
- [x] Migration sırasında bağlantı koparsa hazırlık toparlanır, dosyalar bir kez uygulanır
- [x] Yarıda durdurulan hazırlığın çıkış kodu 0 değildir, servislerinki 0'dır
- [x] Aynı anda başlayan 10 hazırlıktan sonra 5.000 kullanıcı vardır
- [x] İkinci açılışta veri çoğalmaz; hazırlık 8 gün sonrasının saatiyle çalışınca da bütün satırlar aynı kalır
- [x] İzni kapatılan kişinin izni, hazırlık tekrar çalışınca kapalı kalır
- [x] Case'in örnek brief'inin kitlesinde SMS ve email sayıları sıfırdan büyük ve birbirinden farklıdır
- [x] Veride ismi boş ve ismi 18 karakterden ("değerli müşterimiz") uzun kişiler vardır
- [x] Gelecek tarihli olay yoktur
- [x] Bilinen şehirlerin kişi sayıları toplamı kullanıcı sayısına eşittir, listede olmayan şehir kaydedilemez
- [x] Aynı sabit saatle boş iki veritabanına kurulunca bütün kullanıcı ve olay satırları aynıdır
- [x] 81 ilin hepsinde kullanıcı vardır, sayılar Karar 13'teki oranlarla uyuşur
- [x] 2018 ve 2040 saatleriyle kurulunca olayların kurulum anına uzaklığı aynıdır ve kimse 18'den küçük değildir (içeride okunan gizli saati yakalar)
- [x] 29 Şubat'ta ve Türkiye saatiyle 00:30'da kurulunca kimse 18'den küçük değildir, yaş gruplarının sayıları değişmez
- [x] Sepetini bırakanların şehir ve izin oranları genel oranlara yakındır (en fazla 5 puan fark)
- [x] Sepetini bırakanların yarısının hiç alışverişi yoktur, yarısının 30 günden eski alışverişi vardır
- [x] Email ve telefon boş veya tekrar eden kayıt reddedilir; bütün emailler `@example.com`, bütün telefonlar `+90 000` ile üretilir
- [x] Sahte veri yazılırken bağlantı koparsa hazırlık toparlanır, olaylar doğru ana göre bir kez yazılır
- [x] Hazırlık kullanıcıları yazıp olayları yazamadan ölürse, tekrar çalışınca sayılar temiz kurulumla aynı olur

### 3. Kitle kuralı
Doğrulama, SQL kurma, kanal başına sayı.
- [ ] Küçük kullanıcı tablosunda doğru kişiler seçilir (hiç alışveriş yapmayan, sepetten önce alışveriş yapan, sık alışveriş yapan, tam sınır anındaki); tablonun saati sabittir. Tam 30 × 24 saat önceki olay sayılır, 1 saniye eskisi sayılmaz
- [ ] Yaş sınırının iki ucundaki kişi seçilir; doğum tarihi boş olan yaş koşuluna, cinsiyeti belirtilmemiş olan cinsiyet koşuluna girmez
- [ ] Doğum günü gelen kişi Türkiye saatiyle 23:59:59'da eski, 00:30'da yeni yaşındadır; bağlantının saat dilimi değişse de sonuç aynıdır
- [ ] 29 Şubat doğumlu 28 Şubat'ta 25, 1 Mart'ta 26 yaşındadır ve hiçbir gün iki yaş grubuna birden girmez
- [ ] 18'den küçük, ters (`min` > `max`) ve sınırsız yaş koşulu ile bilinmeyen cinsiyet değeri reddedilir
- [ ] 3 sepet ve 2 alışverişi olan kişi "en az 4 sepet ve en az 1 alışveriş" kuralına girmez, "en az 3 ve en az 2" kuralında bir kez sayılır
- [ ] Sahte veride örnek brief beş büyük şehrin her birinde, "50 yaş üstü ve sık alışveriş yapan" kitlesi de ülke genelinde boş çıkmaz
- [ ] Yalnızca gün sayısı değişince sonuç değişir: "alışverişi yok" için 30, 180 ve 365 gün farklı sayılar verir
- [ ] Küçük test tablosu 2018 ve 2040 saatlerine göre kurulunca her kural aynı kişileri seçer
- [ ] Aynı sahte veriyle 7 ve 31 gün sonrasının saatinde sayım yapılır, README'deki eskime sınırlaması bu sonuca göre yazılır
- [ ] Hesap anından 1 saniye sonraki olay sayılmaz
- [ ] Boş kural, bilinmeyen alan ve SQL denemesi reddedilir

### 4. Mock provider
Hata, gecikme, 429, kabul edip bağlantıyı koparma.
- [ ] Aynı anahtarla gelen iki istek tek kabul sayılır, yeniden başlatmadan sonra da
- [ ] 429 ve 500 alan istekler de zamanı ve cevabıyla kaydedilir; aynı anahtarın sonraki denemesi kabul edilebilir
- [ ] Mock tablolarını kendi kurar; hazır olmadan gelen istek bağlantı reddi alır, sonra aynı anahtar tek kez kabul edilir
- [ ] İstemci cevabı beklemeden vazgeçse de istek kaydedilir; aynı anahtarla tekrar gelince 2 istek, 1 kabul görünür

### 5. Onay ve kuyruk
- [ ] Aynı anda gelen 10 onay kişi ve kanal başına tek mesaj oluşturur
- [ ] Ekrandaki kanal sayıları oluşan mesaj sayısına eşittir (veri değişmeden, sayım ve onay aynı hesap anıyla)
- [ ] "Son 30 gün" onay anından geriye sayılır, onaydan sonraki olay sayılmaz, `approved_at` kampanyada görünür
- [ ] Onay 2018 ve 2040 saatleriyle verilince `approved_at` ve seçilen kitle verilen saate uyar
- [ ] Eski sürümün onayı ve `confirm_all` olmadan "herkes" onayı reddedilir
- [ ] Onaydan sonra düzenleme ve yeniden üretme reddedilir

### 6. Worker
Sahiplik, hız sınırı, retry, izin.
- [ ] İki worker'da çift gönderim yok, herhangi bir 1 saniyede kanal başına en fazla 100 istek
- [ ] Kabul edip kopan mesaj tek kabulle `sent` olur
- [ ] Worker göndermeden önce ve gönderip yazamadan ölünce iş devralınır
- [ ] Yavaş kalan eski worker'ın sonucu yazılmaz; mesajı aynı worker ikinci kez alsa da eski alışın sonucu yazılmaz
- [ ] 429, 500, 400 alan mesajın üç denemesi de nedeniyle görünür; sonucu boş kalan deneme belirsiz sayılır
- [ ] Normal kapanışta worker elindeki işi bitirir
- [ ] `Retry-After` saniye ve tarih olarak, `message` ve `account` kapsamıyla çalışır; ikisinde de söylenen süreden erken istek gitmez
- [ ] Süre dolunca `unknown` ve `failed` doğru ayrılır, worker'ı çökerten mesaj sonsuza kadar dönmez
- [ ] İzin çekilince yeni istek gitmez; mesaj hız sınırı sırasını beklerken çekilirse `skipped` olur, deneme satırı ve istek oluşmaz
- [ ] Kampanya sonunda `completed` olur

### 7. LLM
Mock LLM, Haiku 5.5, içerik kontrolü, akış.
- [ ] Bozuk JSON, 161 karakterlik SMS, bilinmeyen değişken ve `{{first_name}}'e` bir kez düzelttirilir, yine geçmezse kaydedilmez
- [ ] Mock LLM şehri kelimenin içinden yakalamaz: "avantajlı", "unutulmuş", "çağrı" Van, Muş ve Ağrı sayılmaz; "Van'daki" doğru bulunur
- [ ] Brief'te olmayan link reddedilir
- [ ] Brief %30 derken metinde başka bir indirim oranı reddedilir
- [ ] Claude zaman aşımında, yarıda kopmada ve token sınırında ikinci istek gitmez; önceki metin korunur, kilit açılır
- [ ] `.env`'deki key ile gerçek Claude, key yokken mock çalışır; ekranda hangisi olduğu yazar
- [ ] Aynı anda gelen iki üretimden biri çalışır
- [ ] Tarayıcı bağlantısı kapanınca Claude isteği iptal edilir
- [ ] SMS'i yeniden üretmek email'i ve kitleyi değiştirmez

### 8. Ekranlar ve metrics
Brief ve kitle, içerik ve onay, dashboard.

`/metrics` ile ölçeceklerimiz:
- Kanal ve duruma göre mesaj sayısı (`queued`, `retry_wait`, `sending`, `sent`, `failed`, `unknown`, `skipped`)
- Kanal başına son 10 saniyedeki gönderim hızı
- Toplam deneme, tekrar deneme ve 429 sayısı (hız ve bu sayılar `message_attempts`'ten hesaplanır)
- Kuyrukta bekleyen en eski mesajın yaşı, kanal duraklatıldıysa bitiş zamanı
- Claude istekleri: başarılı, düzelttirilen, geçersiz, hata; ortalama süre

- [ ] Durum sayıları veritabanıyla aynı, toplamları kampanyanın mesaj sayısına eşit
- [ ] Bilinen sayıda 429 ve tekrar deneme üreten testte sayaçlar tam o sayıyı gösterir
- [ ] Gönderim sürerken ölçülen hız kanal başına 100'ü aşmaz
- [ ] İki worker çalışırken sayılar ikisinin toplamıdır
- [ ] Karakter sayacı emojiyi bir sayar
- [ ] Key olmadan brief'ten `completed`'a kadar akış tarayıcıda elle denendi

### 9. Eval
- [ ] Yaklaşık 12 brief Haiku ile çalıştırıldı, sonuç ve SMS akışının görünümü kaydedildi

### 10. Teslim
- [ ] `SIGKILL`, provider ve veritabanı yeniden başlatma elle denendi
- [ ] README son halini aldı: kurulum, mimari, denenenler, bilinen sınırlamalar
- [ ] `ai-sessions/`: ham kayıtlar maskelendi, `README.md` yazıldı
- [ ] Temiz klonda `docker compose up` ve `make test` geçti
- [ ] Geçmişte key ve kişisel bilgi tarandı, repo public yapıldı

## Kapsam dışı
Zamanlanmış gönderim, A/B, dile göre içerik, CI, onaydan sonra "Durdur" butonu.

## Konuşulacak fikirler
Yeni fikirler ait olduğu adımla buraya yazılır, o adıma gelince konuşulur.

- **Adım 6:** 15 dakikalık süre ilk denemede başlıyor (Karar 6). Worker deneme satırını açamadan hep çökerse süre başlamaz ve mesaj sonsuza kadar döner; Karar 11 bunun olmayacağını söylüyor. Çelişki giderilmeli.
- **Adım 6:** Sahipliğini kaybeden worker'a geç gelen cevap deneme satırına yazılsın mı?
- **Adım 6:** Postgres'te `now()` transaction başındaki anı verir. Kanal kilidini bekleyen worker'ın saati eskir ve sınırı aşabilir. Hız sınırında `clock_timestamp()` kullanılsın mı? Testi: kanal satırı 2 saniye kilitlenir, bekleyen 20 isteğin aralıklarına bakılır.
- **Adım 6:** `claim_no` istek atılmadan hemen önce de kontrol edilsin mi?
- **Adım 6:** 401/403 yüzünden duran kanal nasıl yeniden açılacak? Karar 6 durdurmayı söylüyor, açmayı söylemiyor. O sırada kampanya `sending` durumunda kalır.
- **Adım 7:** Claude isteğinin zaman aşımı kaç saniye olacak?
- **Adım 7:** Brief "gençler" deyip yaş vermezse Claude bir aralık mı önersin, pazarlamacıya mı sorulsun?
- **Adım 8:** `/metrics` JSON mu, Prometheus biçimi mi?
