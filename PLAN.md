# Plan

**Şu an buradayız:** Kararlar tamam (`DECISIONS.md`). Adım 1 (iskelet), Adım 2 (tablolar ve sahte kullanıcılar), Adım 3 (kitle kuralı), Adım 4 (mock provider) ve Adım 5 (onay ve kuyruk) bitti. Sıradaki iş: Adım 6, worker. Kararları verildi (Karar 3, 6, 7), kodu henüz yok. Koda başlamadan yalnızca Adım 6'nın test listesi ve aşağıdaki "Adım 6, onay bekleyen küçük ayrıntılar" onaylatılacak.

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
- [x] Küçük tabloda her kural doğru kişileri seçer: hiç almayan, sepetten önce alan, sık alan, tam sınır anındaki, 1 saniye eski ve 1 saniye sonraki. 3 sepet ve 2 alışveriş çarpılıp 6 sayılmaz, bilgisi boş olan o koşula girmez. Tablonun saati 2018'dir, gizlice bugünü okuyan kod burada düşer
- [x] Yaş Türkiye takvimine göre hesaplanır: 23:59:59 ve 00:30, 29 Şubat doğumlu, sınırın iki ucu; bağlantının saat dilimi sonucu değiştirmez
- [x] Bozuk kural reddedilir: boş kural, bilinmeyen alan, SQL denemesi, eksik alan, aralık dışı değer, `at_least 0`, ikinci şehir, yaş veya cinsiyet koşulu
- [x] Sahte veride örnek brief 135 SMS ve 153 email verir; "en fazla 100 alışveriş" herkesi seçtiği için ek onay gerektirir
- [x] Şehir adı büyük/küçük harf ve Türkçe karakter farkıyla da bulunur; içinde tanınmayan şehir olan kural tümden reddedilir
- [x] Bir kez ölçülür, kalıcı test değildir: 7 ve 31 gün sonraki saatte kişi sayısı. README'deki eskime sınırlaması buna göre yazılır

### 4. Mock provider
Hata, gecikme, 429, kabul edip bağlantıyı koparma (Karar 15).
- [x] Aynı anahtarla aynı anda gelen 10 istek tek kabul sayılır; mock tablolarını kendi kurar ve yeniden açılınca da kabul tek kalır. Aynı anahtar başka alıcı veya metinle gelirse 422 alır
- [x] 429 ve 500 alan istekler gerçek geliş anıyla, istemcinin gördüğü cevap ve `Retry-After` ile kaydedilir; mock arada yeniden başlasa da deneme sayısı unutulmaz, sonraki deneme kabul edilir
- [x] İstemci beklemeden vazgeçse de, mock kabul edip bağlantıyı koparsa da kayıt durur; tekrar gelince 2 istek, 1 kabul görünür
- [x] Bir kanalda 1 saniyedeki 101. istek `account` 429'u alır, kabul edilmiş mesajın tekrarı olsa bile; diğer kanal etkilenmez, süre dolunca kanal açılır ve planlı hata atlanmamış olur
- [x] Hata oranları Karar 15'teki gibidir, 429'ların yarısı saniye, yarısı tarih biçimindedir

### 5. Onay ve kuyruk
Kampanya ve mesaj tabloları, düzenleme ve onay adresleri (Karar 7, 8, 16). Brief'ten kampanya oluşturma Adım 7'de.
- [x] Aynı anda gelen 10 onay kişi ve kanal başına tek mesaj oluşturur, hepsi aynı sonucu alır; onay beklerken kaydedilen düzenleme görülmeden onaylanmaz
- [x] 2018 saatiyle verilen onay beklenen kişi ve kanal listesini oluşturur; sayılar ekrandaki sayımla, `approved_at` verilen saatle aynıdır, onaydan sonraki olay sayılmaz. Kapatılan kanala mesaj oluşmaz
- [x] Reddedilen onayda mesaj oluşmaz ve kampanya taslak kalır: eski sürüm, `confirm_all` eksik, ulaşılabilen kimse yok, kural yok, kanal seçilmemiş, seçili kanalın metni bozuk
- [x] Onaydan sonra ve eski sürümle düzenleme reddedilir; insanın değiştirdiği indirim ve link yalnızca uyarı verir
- [x] SMS tek kişide 161 karaktere çıkarsa onay durur, 160'ta geçer; izni olmayan kişi durdurmaz. SMS telefona, email email adresine, doğru isimle yazılır
- [x] Onay yarıda ölürse ne mesaj ne onay kalır; tekrar onaylanınca hepsi oluşur

### 6. Worker
Sahiplik, hız sınırı, retry, izin (Karar 3, 6, 7). Bekleme süreleri worker'a parametre verilir. Testler gerçek dakikaları beklemez: başlangıç zamanı ve sahiplik süresi veritabanında geriye yazılır.
- [ ] İki worker'da çift gönderim yok, herhangi bir 1 saniyede kanal başına en fazla 100 istek (mock'ta `account` 429'u 0). Her isteğin `content_hash`'i kendi `messages` satırıyla eşleşir: doğru kişiye doğru metin gider, email konusu dahil
- [ ] Hız sınırında saat kilitten sonra okunur: kanal satırı 300 ms kilitlenir, bekleyen 20 isteğin sırası kilit açılmadan önceye düşmez ve üst üste binmez
- [ ] Kabul edip kopan mesaj tek kabulle `sent` olur. Kopma daha önce kullanılmış bir bağlantıda olur ve mock'taki istek sayısı deneme satırı sayısına eşittir (Go'nun gizli tekrarını yakalar)
- [ ] Göndermeden önce veya gönderip yazamadan duran worker'ın işi devralınır, tek kabul olur. Eski worker uyanınca istek atmaz, mesajın durumunu değiştirmez, geç cevabı kendi deneme satırına yazılır. Mesajı aynı worker ikinci kez alsa da böyledir (geç cevap yenisinden farklı olmalı, yoksa hata görünmez)
- [ ] 429, 500, 400 alan mesajın üç denemesi de nedeniyle görünür ve `unknown` olur; 429, 400 alan `failed` olur
- [ ] Kapanışta yoldaki istek biter ve sonucu yazılır, gönderilmemiş mesaj kuyruğa döner
- [ ] `Retry-After` saniye ve tarih olarak, `message` ve `account` kapsamıyla çalışır; ikisinde de söylenen süreden erken istek gitmez. Eksik, bozuk, negatif, geçmiş ve çok büyük değerler birim testindedir
- [ ] Bitiş tablosu: geçmiş {deneme yok, yalnızca 429, 500, sonucu boş} × neden {süre doldu, izin çekildi}. Süre: belirsiz geçmiş `unknown`, diğerleri `failed`. İzin: belirsiz geçmiş `unknown`, diğerleri `skipped`. Hiçbirinde yeni istek gitmez
- [ ] 15 dakika ilk alışta başlar. Hiç denenmemiş mesaj düzgün bırakılınca sıfırlanır; denenmiş mesajda ve çöken worker'da sıfırlanmaz
- [ ] Mesaj hız sınırı sırasını beklerken izin çekilirse `skipped` olur, deneme satırı ve istek oluşmaz. Yalnızca SMS izni çekilen kişiye email gider
- [ ] 401, 403, 404'te kanal 60 saniye durur, diğer kanal devam eder, süre dolunca kendiliğinden sürer; neden kayıtlıdır
- [ ] Bütün mesajlar bitince kampanya `completed` olur; iki worker son iki mesajı aynı anda bitirse de (50 kampanya, birer SMS ve email)

### 7. LLM
Mock LLM, Haiku 5.5, içerik kontrolü, akış.
- [ ] Bozuk JSON, 161 karakterlik SMS, bilinmeyen değişken ve `{{first_name}}'e` bir kez düzelttirilir, yine geçmezse kaydedilmez
- [ ] Mock LLM şehri kelimenin içinden yakalamaz: "avantajlı", "unutulmuş", "çağrı" Van, Muş ve Ağrı sayılmaz; "Van'daki" doğru bulunur
- [ ] Brief'te olmayan link reddedilir
- [ ] Brief %30 derken metinde başka bir indirim oranı reddedilir
- [ ] Claude zaman aşımında, yarıda kopmada ve token sınırında ikinci istek gitmez; önceki metin korunur, kilit açılır
- [ ] `.env`'deki key ile gerçek Claude, key yokken mock çalışır; ekranda hangisi olduğu yazar
- [ ] Aynı anda gelen iki üretimden biri çalışır; üretim sürerken gelen onay ve düzenleme reddedilir
- [ ] Onaydan sonra yeniden üretme reddedilir
- [ ] Kitle kuralı değişince eski metinler silinir, yenisi üretilmeden onay verilemez
- [ ] Yalnızca seçilen kanalın metni üretilir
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

- **Adım 6, onay bekleyen küçük ayrıntılar** (Claude'un önerileri; koda başlamadan Alper'e tek mesajda sorulacak):
  - Sahiplik, deneme satırı açılırken 30 saniyeye yenilensin. Yoksa sırada bekleyen mesajın sahipliği istek yoldayken bitebilir.
  - Listede olmayan HTTP kodları: 3xx (izlenmeden) ve 405, 404 gibi kanalı durdursun; 408 ve diğer 5xx belirsiz sayılıp tekrar denensin; kalan 4xx mesajı bitirsin.
  - Sırası 50 ms'den fazla geçmiş yer kullanılmasın, yenisi alınsın. Yoksa takılıp açılan worker birikmiş sıraları birden gönderir.
  - İkinci bir duraklama öncekini kısaltmasın; sahipliğini kaybeden worker'a geç gelen `account` 429'u da kanalı duraklatsın.
  - Worker'da her goroutine tek mesaj alıp bitirsin, elde bekleyen mesaj birikmesin. Goroutine sayısı ölçülerek seçilsin (hedef kanal başına 95/sn, mesajların %5'i 2 saniye sürüyor).
- **Adım 7:** Claude isteğinin zaman aşımı kaç saniye olacak?
- **Adım 7:** Brief "gençler" deyip yaş vermezse Claude bir aralık mı önersin, pazarlamacıya mı sorulsun?
- **Adım 7:** Pazarlamacı metni baştan ürettirmek yerine "şu kısmı değiştir" diyebilsin (Alper'in fikri). Claude'a mevcut metin ve istek gider. Konuşulacak: Claude başka yeri de değiştirirse bunu nasıl göstereceğiz, istekte yazan yeni indirim oranı kontrolden nasıl geçecek?
- **Adım 8:** `/metrics` JSON mu, Prometheus biçimi mi?
