# Plan

**Şu an buradayız:** Kararlar tamam (`DECISIONS.md`). Adım 1 (iskelet), Adım 2 (tablolar ve sahte kullanıcılar), Adım 3 (kitle kuralı), Adım 4 (mock provider), Adım 5 (onay ve kuyruk), Adım 6 (worker), Adım 7 (LLM) ve Adım 8 (ekranlar ve metrics) bitti. Worker'ın parçaları: `internal/queue` (alma, sıra, son kontrol, sonucu yazma), `internal/provider` (HTTP isteği ve cevabın yorumu), `internal/worker` (hepsini birleştiren döngü). Adım 9 (eval) bitti: araç `internal/eval`, `make eval`; gerçek Claude ile dört tur atıldı, ilki ve sonuncusu işaretlendi, sonuçlar README'de. Adım 10'un çökme denemesi yapıldı. README son halini aldı, temiz klon denendi, `ai-sessions/` hazır, repo public. Adım 10 bitti, kalan iş yok; repo linki maile yanıt olarak gönderilir. Adım 7'de (LLM) üretim kilidinin veritabanı kısmı bitti (`internal/campaign/generation.go`), Claude'un metnini kaydetmeden önceki kontrol (`internal/campaign/check.go`), Claude'dan kitle kuralını alan istemci (`internal/llm`: istek, cevabın okunması, süreler, tekrar, tek düzeltme), key yokken kitle çıkaran mock (`internal/llm/mock.go`) ve brief'ten kampanya açan, brief'i değiştiren adresler (`internal/api/brief.go`), SMS ve email metnini akıtarak yazdıran ve "Ne değişsin?" isteğini uygulayan adres (`internal/api/generate.go`) yazıldı. Gerçek Claude ile denendi, Adım 7 bitti. Adım 8'in `/metrics` parçası bitti (Karar 17). Ekran testlerinin nasıl olacağı (Karar 11) ve kitle ile metinleri kimin ürettiğinin saklanması (Karar 5) kararlaştı. Kaynak bilgisi veritabanına yazılıyor ve cevaplarda dönüyor (`0006_sources.sql`). `GET /api/campaigns/{id}` yazıldı (`internal/campaign/view.go`). Ekranların düzeni kararlaştı (Karar 10). Vue iskeleti kuruldu (`web/`): `api` sayfayı sunar, `make test` ekran testlerini de çalıştırır, örnek cevaplar gerçek API'den gelir. Brief ve kitle ekranı bitti (`BriefCard.vue`, `AudienceCard.vue`; ekranın durumu `state.ts`'te). Yarısı metin veya onay ekranını bekleyen testler açık duruyor. Sayacın neyi sayacağı kararlaştı (Karar 8): API en uzun alıcıları döner (`preview.go`), ekran metni doldurup sayar (`text.ts`). Metinler ekranı bitti (`TextsSection.vue`, `TextCard.vue`, `PreviousText.vue`, `SaveBar.vue`): üretme, akış, elle düzenleme, "Kaydet", "Ne değişsin?", "Eskiye dön", "Benimkini kullan". Son kampanyalar listesi kararlaştı (Karar 10). Onay ekranı bitti (`BeforeSending.vue`, `PreviewCard.vue`, `SaveBar.vue`; onayın neden kapalı olduğunu `approval.ts` bulur). Gönderim ekranı bitti (`SendingView.vue`, `ChannelProgress.vue`, `SentCard.vue`): saniyede bir yenilenen sayılar, duran kanal, bağlantı kopması ve altta ne gönderildiği. Son kampanyalar listesi bitti (`internal/campaign/recent.go`, `RecentCampaigns.vue`). Adım 8 bitti. Test ajanı bu adım için çalıştı, seçilen testler listede. Biten kararlar: düşünme seviyesi, süreler ve tekrar, Claude'un reddi ve bitiş nedenleri (Karar 5), "gençler" gibi belirsiz brief ve sözlük dosyası (Karar 4), brief'i yarım anlayan mock (Karar 5), şehirde "hariç" (Karar 4, kodu ve testi hazır), "Ne değişsin?" kutusu ve oraya yazılan indirim oranı (Karar 5), kanallarda farklı oran uyarısı (Karar 16, kodu ve testi hazır), üretim ve brief değiştirme isteğinin sürüm taşıması, brief'in Claude'a JSON alanı olarak ve uzunluk sınırıyla gitmesi (Karar 5), Claude'un büyük/küçük harf farkı (Karar 4). Kaydedilmemiş elle düzenleme, "Yenile" ve ilk brief'te çift tıklama da kararlaştı (Karar 5).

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
- [x] "Ankara hariç" Ankara dışındaki herkesi seçer, "yalnızca Ankara" ile toplamı her kanalda bütün kullanıcılardır; tanınmayan şehrin hariç tutulması reddedilir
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
- [x] SMS ve email'de farklı indirim oranı uyarı verir, onayı durdurmaz; aynı oranın farklı yazımı, oranı olmayan kanal ve kapalı kanal uyarı vermez
- [x] SMS tek kişide 161 karaktere çıkarsa onay durur, 160'ta geçer; izni olmayan kişi durdurmaz. SMS telefona, email email adresine, doğru isimle yazılır
- [x] Onay yarıda ölürse ne mesaj ne onay kalır; tekrar onaylanınca hepsi oluşur

### 6. Worker
Sahiplik, hız sınırı, retry, izin (Karar 3, 6, 7). Bekleme süreleri worker'a parametre verilir. Testler gerçek dakikaları beklemez: başlangıç zamanı ve sahiplik süresi veritabanında geriye yazılır.
- [x] İki worker'da çift gönderim yok, herhangi bir 1 saniyede kanal başına en fazla 100 istek (mock'ta `account` 429'u 0). Her isteğin `content_hash`'i kendi `messages` satırıyla eşleşir: doğru kişiye doğru metin gider, email konusu dahil
- [x] Hız sınırında saat kilitten sonra okunur: kanal satırı 300 ms kilitlenir, bekleyen 20 isteğin sırası kilit açılmadan önceye düşmez ve üst üste binmez
- [x] Kabul edip kopan mesaj tek kabulle `sent` olur. Kopma daha önce kullanılmış bir bağlantıda olur ve mock'taki istek sayısı deneme satırı sayısına eşittir (Go'nun gizli tekrarını yakalar)
- [x] Göndermeden önce veya gönderip yazamadan duran worker'ın işi devralınır, tek kabul olur. Eski worker uyanınca istek atmaz, mesajın durumunu değiştirmez, geç cevabı kendi deneme satırına yazılır. Mesajı aynı worker ikinci kez alsa da böyledir (geç cevap yenisinden farklı olmalı, yoksa hata görünmez)
- [x] 429, 500, 400 alan mesajın üç denemesi de nedeniyle görünür ve `unknown` olur; 429, 400 alan `failed` olur
- [x] Kapanışta yoldaki istek biter ve sonucu yazılır, gönderilmemiş mesaj kuyruğa döner
- [x] `Retry-After` saniye ve tarih olarak, `message` ve `account` kapsamıyla çalışır; ikisinde de söylenen süreden erken istek gitmez. Eksik, bozuk, negatif, geçmiş ve çok büyük değerler birim testindedir
- [x] Bitiş tablosu: geçmiş {deneme yok, yalnızca 429, 500, sonucu boş} × neden {süre doldu, izin çekildi}. Süre: belirsiz geçmiş `unknown`, diğerleri `failed`. İzin: belirsiz geçmiş `unknown`, diğerleri `skipped`. Hiçbirinde yeni istek gitmez
- [x] 15 dakika ilk alışta başlar. Hiç denenmemiş mesaj düzgün bırakılınca sıfırlanır ve mesaj sıradaki eski yerine döner, sona düşmez; denenmiş mesajda ve çöken worker'da sıfırlanmaz
- [x] Mesaj hız sınırı sırasını beklerken izin çekilirse `skipped` olur, deneme satırı ve istek oluşmaz. Yalnızca SMS izni çekilen kişiye email gider
- [x] 401, 403, 404, 405 ve 3xx'te kanal 60 saniye durur, diğer kanal devam eder, süre dolunca kendiliğinden sürer; neden kayıtlıdır
- [x] Sahipliği bitmek üzere olan mesaj gönderilirken süre yenilenir, istek yoldayken öbür worker onu alamaz
- [x] Tek mesajdaki panic yalnızca o mesajı etkiler; istek yoldayken veritabanı koparsa sonuç yine yazılır, mesaj ikinci kez gönderilmez
- [x] Karar 6'daki her HTTP kodu doğru sonucu verir, 3xx izlenmez (birim testi)
- [x] Sırasının üstünden 25 ms'den fazla geçen mesaj o sırayla gönderilmez, yenisini alır
- [x] Son kontrolün cevabı bir kez 200 ms veya her seferinde 100 ms gecikse de istek sırasından en fazla 25 ms sonra çıkar. O sırada kapanış gelirse deneme satırı silinir, mesaj kuyruğa döner
- [x] Gerçek imaj ve diskte 15.000 mesaj: `account` 429'u 0, hız 190/sn, istek sayısı deneme satırı sayısına eşit
- [x] Veritabanı 30 ms ve 150 ms gecikmeliyken tek kalan mesaj gönderilebilir, istek sırasından önce çıkmaz
- [x] Kısa duraklama uzunu kısaltmaz; sahipliğini kaybetmiş worker'a geç gelen `account` 429'u da kanalı durdurur
- [x] Bütün mesajlar bitince kampanya `completed` olur; iki worker son iki mesajı aynı anda bitirse de (50 kampanya, birer SMS ve email)

### 7. LLM
Mock LLM, Haiku 5.5, içerik kontrolü, akış.
- [x] Bozuk JSON, 161 karakterlik SMS, bilinmeyen değişken ve `{{first_name}}'e` bir kez düzelttirilir, yine geçmezse kaydedilmez
- [x] "Not_in" ile "not_in", "At_most" ile "at_most" aynı kişileri seçer; "City" ile "city" iki ayrı koşul sayılmaz, "notin" reddedilir. Veritabanına düzeltilmiş kural yazılır
- [x] Şemadaki her nesnenin bütün alanları zorunludur; yaşın boş sınırı `null` gelir ve kabul edilir. `status` koşullardan önce yazdırılır
- [x] Mock LLM şehri kelimenin içinden yakalamaz: "avantajlı", "unutulmuş", "çağrı" Van, Muş ve Ağrı sayılmaz; "Van'daki" doğru bulunur
- [x] Mock'ta "gençler" 18-25 olur ve bu aralık `sozluk.md`'dekiyle aynıdır; brief yaş veriyorsa brief'teki yaş kullanılır
- [x] Mock'ta "Ankara hariç", "Ankara dışındaki" ve "İstanbul ve Ankara hariç" `not_in` olur
- [x] Mock "kadınlar hariç", "VIP", "harcama" ve "sık" gelince durur: kural kaydedilmez, pazarlamacıya sorulur; ekli halleri ("VIP'lere") de durdurur, başka kelimenin içinde geçince ("sıkıcı olmasın") durdurmaz
- [x] Mock durunca cevapta takıldığı kelime ve ne yapılabileceği yazar
- [x] Mock'ta "İstanbul veya Ankara" iki şehri seçer, "İstanbul'da olan veya alışveriş yapmayan" sorulur
- [x] Mock tanımadığı ama riskli listede olmayan kelimede ("İstanbul'daki öğrenciler") devam eder ve cevap mock uyarısını taşır; case'in örnek brief'i sorusuz geçer
- [x] Mock olumsuz ifadede kitleyi ters çevirmez: "İstanbul dışı" hariç tutar; "Ankara'dakilere gönderme", "oturmayanlar" ve "Ankara dahil edilmesin" sorulur. "Fırsatı kaçırma" sormaz
- [x] Mock gördüğü sınırı düşürüp kitleyi genişletmez: "Ege Bölgesi'ndeki", "antepteki", "antepte yaşayan", "sepetinde ürün bekleyen", koşula bağlanmayan "son 7 günde", "yaş" yazmayan "18-25 arası", "iki kez" ve "1,5 aydır" sorulur. "Son 3 gün!" sormaz
- [x] Mock'ta "Tüm müşterilere Rize çayında %20" ve "Ankara'dan herkese" sorulur; "İstanbul'daki herkese", "Tüm İstanbullulara", "Tüm İstanbul müşterilerine" ve "Ankara hariç herkese" sorulmaz
- [x] Rastgele ve bozuk brief mock'u çökertmez, sonuç hep geçerli kural veya sorudur
- [x] Kitle isteğinde sözlük system prompt'ta gider; brief, istek ve kayıtlı metin kullanıcı mesajında ayrı JSON alanlarıdır. İçinde tırnak, satır sonu ve `"}` olan brief kendi alanında aynen kalır, system prompt'a hiç girmez
- [x] 2.000 karakterlik brief ve 500 karakterlik "Ne değişsin?" isteği geçer, bir fazlası Claude'a gitmeden anlaşılır hatayla reddedilir; Türkçe harf bir sayılır, kilit alınmaz
- [x] Üretilen metnin bütün hataları birlikte bulunur, yalnızca o kanala bakılır; uzunlukta izni olmayan kişi sayılmaz, Claude'a giden hatada kişinin adı yoktur
- [x] Brief'te olmayan link reddedilir
- [x] Brief %30 derken metinde başka bir indirim oranı reddedilir
- [x] İçerik üretiminde metin akmaya başladıktan sonra zaman aşımında, kopmada ve token sınırında ikinci istek gitmez; önceki metin korunur, kilit açılır
- [x] Claude baştan veya metin akarken reddederse tek istek gider, kayıtlı metin ve sürüm durur, kilit açılır ve hata olayı reddi belirtir. Kitle aşamasında ret gelirse kural kaydedilmez
- [x] Bitiş nedeni JSON'dan önce kontrol edilir: içinde geçerli JSON olsa da `refusal`, `max_tokens` veya tanınmayan nedenle biten cevap kaydedilmez, düzelttirilmez
- [x] `schema_enforcement_failed` gelince aynı istek bir kez yeniden gider; ikincisi de geçmezse üçüncü istek gitmez, hiçbir şey kaydedilmez
- [x] Hiç metin üretilememiş kampanyanın metni elle yazılıp onaylanabilir
- [x] Metin akmaya başlamadan gelen 429, 5xx, kopma ve zaman aşımı en fazla 2 kez tekrar denenir (toplam 3 istek); 400 ve 401'de tek istek gider. Kütüphane gizli tekrar yapmaz, `Retry-After`'dan önce istek gitmez
- [x] Toplam süre dolunca üretim biter ve kilit açılır; 30 saniyeden uzun süren sağlıklı üretim kesilmez (süreler testte kısaltılır). `api` kapanırken süren üretimin kilidi açılır
- [x] `.env`'deki key ile gerçek Claude, key yokken mock çalışır; cevapta hangisi olduğu yazar. Key yanlışsa (401) anlaşılır hata döner, tek istek gider, mock metni gelmez. Gerçek key ile denendi: kitle çoğunlukla 1-2,5 sn, metin 1-2,5 sn sürdü, ikisinde de en uzunu 5 saniyenin altındaydı, key loga yazılmadı
- [x] Metin talimatındaki örnekler kendi kontrolümüzden düzeltmesiz geçer, talimattaki 140 ve 60 karakter sınırını aşmaz
- [x] Aynı anda gelen iki üretimden biri çalışır; üretim sürerken güncel sürümle gelen onay, düzenleme, ikinci üretim ve brief değiştirme "sürüm eski"den farklı, kendi koduyla reddedilir. Üretim başarısız bitince aynı sürümle düzenleme geçer
- [x] Eski sürümle gelen "yeniden üret", "Ne değişsin?" ve brief değiştirme reddedilir: Claude'a istek gitmez, kilit alınmaz, diğer sekmede elle yazılan metin durur
- [x] Aynı sekmede art arda iki üretim, "bitti" olayındaki sürümle reddedilmeden çalışır; başarısız üretim sürümü artırmaz, ardından aynı sürümle yeniden üretilebilir
- [x] Brief değiştir, üret, düzenle, onayla zinciri yalnızca cevaplardaki sürümle, yenilemeden geçer
- [x] Onaydan sonra yeniden üretme, "Ne değişsin?" ve brief değiştirme reddedilir
- [x] Brief değişip kural başarıyla çıkınca, kural aynı kalsa bile (yalnızca indirim oranı değişse de) eski metinler silinir; yenisi üretilmeden veya elle yazılmadan onay verilemez
- [x] 30 günlük kampanyada brief 7 güne çevrilir, Claude reddeder: brief, kural, metinler ve sürüm değişmez. Zaman aşımı, geçersiz kural ve belirsiz istekte de aynıdır
- [x] Key olmadan brief'ten kampanya açılır, metin elle yazılır ve onaylanır. Cevap kuralı, kanal başına kişi sayısını, hangi LLM olduğunu ve mock uyarısını taşır
- [x] Kural çıkmayınca yeni kampanya satırı açılmaz, hata pazarlamacıya ne yapacağını söyler; key ne cevapta ne logda görünür
- [x] Brief değişirken tarayıcı veya `api` kapanırsa Claude isteği kesilir ve kilit hemen açılır. Diğer adreslerin 30 saniyelik süresi bu isteği kesmez
- [x] Brief'te "veya" geçip kuralda birden çok şehir yoksa uyarı gelir ve metin düzenlenince de kalır; "veyahut" uyarmaz
- [x] Yalnızca seçilen kanalın metni üretilir
- [x] Tarayıcı bağlantısı kapanınca Claude isteği iptal edilir, üretim kilidi hemen açılır, önceki metin durur
- [x] SMS'i yeniden üretmek email'i ve kitleyi değiştirmez
- [x] "Ne değişsin?" isteğinde Claude'a kayıtlı metin ve istek ayrı ayrı gider; yalnızca o kanalın metni değişir, brief ve kural aynı kalır. Metni boş kanalda istek reddedilir
- [x] "Ne değişsin?"de istekteki veya kayıtlı metindeki %40 kabul edilir ve uyarı verir, Claude'un eklediği %50 reddedilir; aynı %40 baştan üretimde reddedilir. Link için de aynıdır
- [x] Key yokken "Ne değişsin?" metni ve sürümü değiştirmez, mock'un bunu yapamadığını söyler
- [x] Kilidinin süresi dolan üretim geç bitince, arada yalnızca düzenleme, yalnızca onay veya yalnızca yeni üretim olduysa hiçbir şey yazmaz; üçü ayrı ayrı, hem üretimde hem brief değiştirmede denenir. Yeni üretimin kilidi durur ve o üretim normal kaydeder. Arada hiçbir şey olmadıysa kaydeder. Kilit, sürüm ve durum kontrolü tek tek silinince test düşer
- [x] Koşul listesi dolu olsa da `status` `ok` değilse kural kaydedilmez. `unsupported` ve `needs_clarification` pazarlamacıya soru olarak döner; `status` yoksa veya tanınmıyorsa bir kez düzelttirilir
- [x] Akan metin nerede bölünürse bölünsün önizlemede bozuk harf görünmez (Türkçe harf, emoji, kaçışlı tırnak) ve sonunda kaydedilen metinle aynıdır. Tarayıcı ilk parçayı Claude bitirmeden görür
- [x] Akış 200 ile başladıktan sonra gelen hata türüne göre ayrılır: metin görünmeden yoğunluk hatası tekrar denenir, kapanış olayı gelmeyen akış tamamlanmış sayılmaz
- [x] Hata olayı gittiğinde kilit açılmıştır: başarısız SMS'in ardından email aynı sürümle hemen üretilir
- [x] "Bitti" olayı yalnızca metin kaydedildikten sonra ve yeni sürümle gelir. Metin kontrolden geçmezse veya kayıt sırasında veritabanı koparsa hata olayı gelir, eski metin ve sürüm durur

### 8. Ekranlar ve metrics
Brief ve kitle, içerik ve onay, dashboard.

`/metrics` ile ölçeceklerimiz:
- Kanal ve duruma göre mesaj sayısı (`queued`, `retry_wait`, `sending`, `sent`, `failed`, `unknown`, `skipped`)
- Kanal başına son 10 saniyedeki gönderim hızı
- Toplam deneme, tekrar deneme ve 429 sayısı (hız ve bu sayılar `message_attempts`'ten hesaplanır)
- Kuyrukta bekleyen en eski mesajın yaşı, kanal duraklatıldıysa bitiş zamanı
- Claude istekleri: başarılı, düzelttirilen, geçersiz, hata; ortalama süre

Açık maddelerin başında nasıl denenecekleri yazar: Go, Vitest veya elle (Karar 11).

- [x] `/metrics`'teki durum sayıları veritabanıyla aynı, gönderim sürerken de toplamları sabittir
- [x] (Go, Vitest) Dashboard'daki durum sayılarının toplamı kampanyanın mesaj sayısına eşit. Durum ve sayılar aynı anda okunur: "Tamamlandı" yazarken bekleyen veya gönderilen mesaj görünmez. "Sonucu bilinmiyor" ile "başarısız" ayrı yazar
- [x] Kampanya, sayıları okuyan iki sorgunun arasında bitince cevap kendi içinde tutarlı kalır. Gerçek imajda 3.408 mesaj giderken 438 kez soruldu, toplam hep aynı kaldı
- [x] Bilinen sayıda 429 ve tekrar deneme üreten testte sayaçlar tam o sayıyı gösterir
- [x] Gönderim sürerken ölçülen hız kanal başına 100'ü aşmaz. Gerçek imajda 7.250 mesajla ölçüldü: en yüksek SMS 94,8, email 95; `/metrics` saniyede bir okunurken `account` 429'u 0
- [x] İki worker çalışırken sayılar ikisinin toplamıdır
- [x] `_total` sayaçları açık deneme satırı silinince azalmaz; silen, işi başkasına geçmiş eski worker olsa da
- [x] Bırakılıp yeniden alınan mesajın ilk isteği tekrar sayılmaz
- [x] Hıza 429 alan ve yoldaki istekler girer, 10 saniyeden eskisi girmez
- [x] Veritabanı yokken ve sorgulardan biri patlayınca `/metrics` 503 döner, gövdede hiç sayı yoktur
- [x] Hiçbir şey olmamışken bütün satırlar 0'dır; tabloya yeni durum eklenirse test düşer
- [x] Claude sayacı her işi bir kez sayar; mock, vazgeçen tarayıcı ve veritabanı hatası sayılmaz
- [x] Gerçek imajın çıktısı `promtool check metrics`'ten uyarısız geçer
- [x] (Go) `GET /api/campaigns/{id}` brief'i, kuralı, metinleri, sürümü, durumu, mesaj sayılarını, metindeki sorun ve uyarıları, kitlenin ve metinlerin kaynağını ve üretimin sürüp sürmediğini döner; taslakta kanal başına kişi sayısı da vardır. Olmayan kampanya 404 alır
- [x] (Go) Vitest'in örnek cevapları gerçek API'nin cevabıyla aynı alan adlarına ve tiplere sahiptir; ret cevapları ve akan metnin ham hali dahildir. Alan eklenir, silinir, tipi veya ekranın baktığı bir sabit değişirse test düşer
- [x] (Vitest) Akan metin hangi byte'tan bölünürse bölünsün aynı okunur, yarım harf görünmez. Okuma yarıda bırakılınca istek kesilir
- [x] (Go) Derlenmiş dosyalar saklanır, `index.html` her seferinde sorulur; olmayan dosyanın cevabı saklanmaz
- [x] (Go) Kişi sayısının yanında toplam kullanıcı sayısı da döner ("200 / 5.000 kişi")
- [x] (Go) Taslakta kanal başına, yalnızca o kanala izni olanlardan, bir örnek alıcı ve birkaç kişilik "en uzun" listesi döner. 2.000 rastgele kişide, isim ve şehrin 0-3 kez geçtiği her metinde liste bütün alıcılarla aynı en uzun sonucu verir. İsmi boş olan 18 karakter sayılır
- [x] (Go ve Vitest) Onayın yazdığı mesajlar örnek dosyadadır, ekranın doldurması aynı metni ve uzunluğu bulur. İsmi boş kişi, emoji, iki değişkenli metin ve `{{first_name}}` ile başlayan metin dahildir
- [x] (elle) `make test` önce ekran testlerini (`vue-tsc`, Vitest), sonra Go testlerini çalıştırır. İkisi sırayla bozulup denendi: ilki düşünce ikincisi yine çalıştı, iki durumda da komut hata döndü
- [x] (Vitest) Sayılar istenirken hata gelince son sayılar ekranda kalır ve "bağlantı koptu" yazar; sonraki başarılı cevapta sayılar güncellenir, yazı kalkar
- [x] (Vitest) "Onayla ve gönder" istek atmaz; çubukta kaç SMS ve email gideceği ve geri alınamayacağı yazar. "Vazgeç" geri döner, "Gönder" tek istek atar, çift tıklamada da. Bu sırada metin değişirse adım kapanır
- [x] (Vitest) Onay kapalıyken nedeni "Göndermeden önce"de yazar. Kitle herkesi seçiyorsa kart işaretlenmeden onay kapalıdır, işaretlenince istek `confirm_all` ile gider
- [x] (Vitest) Claude kitleyi sorunca soru brief kutusunun altında çıkar, brief kutuda kalır
- [x] (Go, Vitest) Duran kanal, nedeni ve ne zaman süreceği yalnızca o kanalda yazar. Süresi dolmuş duraklama ve bekleyen mesajı kalmamış kanal için yazmaz
- [x] (Vitest) Sonraki istek öncekinin cevabından 1 saniye sonra gider, kampanya bitince veya ekran kapanınca durur. 5 saniye cevap vermeyen sunucu kopmuş sayılır
- [x] (Vitest) Onaydan hemen sonra taslağın 0 sayıları görünmez, gerçek sayılar beklenir
- [x] (Vitest) "Sonucu bilinmiyor ne demek?" kartı yalnızca sayı 0'dan büyükse çıkar
- [x] (elle) 1312x842 pencerede onay kapalıyken ve Email önizlemesi açıkken bütün uyarılar okunabiliyor
- [x] (Vitest) SMS ve email konusu sayacı yazarken en uzun alıcıya göre değişir, yanında "en uzun alıcıda" yazar; metinde değişken yoksa yazmaz. Emoji bir sayılır
- [x] (Vitest) Uzunluk sınırı aşınca "Göndermeden önce"de "Onay kapalı: SMS en uzun alıcıda 162 karakter" yazar ve onay kapanır, "Metinler kontrolden geçti" yazmaz. Seçilmeyen kanalın uzunluğu onayı durdurmaz
- [x] (Vitest) Önizlemede örnek kişi ile en uzun alıcı arasında geçilir
- [x] (Vitest) Üretim ortasında bağlantı koparsa yarım metin silinir, "Yenile" çıkar ve kaydedilmiş metni getirir. Reddedilen metnin nedeni kendi kanalının yanında yazar, yeni brief kaydedilince eski hatalar gider
- [x] (Vitest) Üretim yarıda kalınca veya reddedilince yarım metin ekrandan silinir, önceki metin geri gelir, kaydedilmediği yazar; metin kutuları elle yazmaya açıktır
- [x] (Vitest) "Ne değişsin?"den ve "yeniden üret"ten sonra eski metin yeninin altında görünür; "Eskiye dön" onu geri getirir ve kaydeder
- [x] (Vitest) İki kanalda kaydedilmemiş metin varken üretim istenince ikisi tek istekle kaydedilir, üretim dönen sürümle başlar. Kayıt reddedilirse üretim isteği gitmez, metinler kutuda kalır
- [x] (Vitest) Kayıt geçip üretim başarısız olunca düzenleme kayıtlı kalır; ekran kayıttan dönen sürümle onaylayabilir ve yeniden üretebilir
- [x] (Vitest) "Kaydet" yalnızca değişen alanları görülen sürümle gönderir. Kayıt başarısız olursa veya kayıt sürerken yazılırsa metin kutuda kalır. "Eskiye dön" kaydedilemezse iki metin de durur
- [x] (Vitest) "Ne değişsin?" başarısız olursa istek kutusunda kalır; metin yokken kapalıdır
- [x] (Vitest) "Yenile"de kutuya güncel metin gelir, kaydedilmemiş metin altta durur; "Benimkini kullan" onu geri getirir ve kaydeder
- [x] (Vitest) İki kanal seçiliyken SMS "bitti" olayından sonra email onun sürümüyle başlar. SMS reddedilirse veya kontrolden geçmezse email yine denenir; key hatasında ve Claude'a ulaşılamayınca denenmez. Hata ve "yeniden üret" yalnızca o kanalın yanında çıkar
- [x] (Vitest) Email üretilirken SMS kutusuna yazılan metin email gelince kaybolmaz, üretim bitince yeni sürümle kaydedilir
- [x] (Vitest) SMS'ten sonra sayfa kapanıp açılırsa SMS durur, üretim kendiliğinden başlamaz, boş kanal için "Email'i üret" çıkar
- [x] (Vitest) Brief kutusunda kaydedilmemiş değişiklik varken üretim butonları kapalıdır
- [x] (Vitest) Kaydedilmemiş metin veya kaydedilmemiş kanal seçimi varken onay verilemez. Kanal kutusunun kaydı başarısız olursa kutu kayıtlı haline döner
- [x] (Vitest) "Ankara hariç" ekranda "hariç" diye yazar
- [x] (Vitest) Brief değişince "herkese gönder" onayı sıfırlanır
- [x] (Vitest) Adresteki kampanya açılır. Olmayan kampanyada hata yazar, sunucuya ulaşılamazsa "Tekrar dene" çıkar; "Yenile" başarısız olursa nedeni görünür
- [x] (Vitest) İlk brief'te buton ilk tıklamada kapanır, çift tıklamada tek istek gider
- [x] (Vitest) Sürüm eski diye reddedilince "Yenile" düğmesi çıkar, güncel metni getirir; "Ne değişsin?" kutusundaki istek ve yazılan brief silinmez. Kutuda kaydedilmemiş brief varken yenilemeden sonra da "kaydedilmedi" yazar ve onay kapalıdır; kayıtlı brief'e dönülünce onay açılır
- [x] (Vitest) Brief değişince metinlerin silineceği önceden uyarılır. Kural çıkmazsa yeni brief kutuda "kaydedilmedi" yazısıyla durur ve onay butonu kapalıdır
- [x] (Go) Mock ile açılan taslağın metnini key eklendikten sonra Claude yazınca yalnızca o kanalın kaynağı model adı olur; kitlenin kaynağı `mock` kalır, uyarısı gelmeye devam eder
- [x] (Go) Elle değişen kanalın kaynağı "elle düzenlendi" olur, diğer kanalınki değişmez. Aynı metni kaydetmek ve kanal seçimini değiştirmek kaynağı değiştirmez. Yeniden üretince kaynak yine LLM olur, brief değişince metinlerin kaynağı silinir. Başarısız üretim kaynağı değiştirmez
- [x] (Vitest) Kitlenin, SMS'in ve email'in kaynağı ekranda ayrı ayrı yazar, sayfa yenilenince de durur. Kitle mock'tansa uyarı kuralın üstündedir. Boş metnin yanında kaynak yazmaz
- [x] (Go) `GET /api/campaigns` son 20 kampanyayı en yenisi üstte döner. Kanal başına gönderilen ve toplam sayı, o kampanyanın kendi cevabındaki sayılarla aynıdır; başka kampanyanın mesajı karışmaz, taslakta sayı 0'dır
- [x] (Vitest) "Son kampanyalar" yalnızca adreste kampanya yokken görünür, satır kampanyanın adresine götürür. Taslakta sayı yazmaz. Liste okunamazsa brief yine gönderilebilir
- [x] (elle) Key olmadan brief'ten `completed`'a kadar akış tarayıcıda elle denendi. Gönderim sırasında `api` durdurulup açıldı: son sayılar ekranda kaldı, "bağlantı koptu" yazdı, `api` dönünce sayılar kendiliğinden güncellendi

### 9. Eval
- [x] 26 brief (Karar 11) Haiku ile çalıştırıldı, sonuç ve SMS akışının görünümü kaydedildi. Alper cevapları tek tek okuyup işaretledi, bilinen 14 ve yeni 12 brief ayrı sayıldı
- [x] Eval her isteğin tam halini, ham cevabı (düzelttirilen ilk cevap dahil), token sayısını ve süreyi dosyaya yazar. API key ve hesap kimliği dosyaya girmez; uygulamanın normal loguna brief ve metin yazılmaz
- [x] Cevap alınamayan brief "sordu" gibi görünmez, kendi nedeni yazar; sonraki brief'ler yine sorulur
- [x] İkinci tur öncekinin raporunu ve içindeki işaretleri ezmez; yarıda kalan tur o ana kadarki cevapları yazar
- [x] Key yoksa mock ile çalışır ve rapor modelin doğruluğunu ölçmediğini yazar
- [x] Rapor kuralı Türkçeye doğru çevirir ("hariç", "en az", "en fazla", yaş sınırları)
- [x] Brief'te "yuzde 20" yazınca metindeki %20 kabul edilir
- [x] "Kadınlara ve gençlere" gibi "ve" ile bağlanan iki grup sorulur (Karar 4). Gerçek Claude ile 10 kez denendi, 10'unda sordu
- [x] (elle) Şehir mesajın konusuysa ("İzmir mağazamız açıldı") metinde geçer, yalnızca kitleyi seçiyorsa geçmez (Karar 8). İlk yarısı gerçek Claude ile bir kez denendi, geçti. İkinci yarısı eval'de ölçüldü: son turda 19 metnin 3'ünde şehir hâlâ geçiyor
- [x] Metinlerde brief'te olmayan bilgi sayıldı: ilk turda 19 metnin 3'ünde, son turda 2'sinde. İlk gerçek denemede görülenler: indirimin kapsamı ("tüm siparişinde %30"), yaş grubuna seslenme ("gençlere yönelik ürünlerimizde"), ürün özelliği ("özenli işçilik"). Bunları kod yakalayamaz, talimat azaltır

### 10. Teslim
- [x] `SIGKILL`, provider ve veritabanı yeniden başlatma elle denendi (29 Aralık, sonucu README'de)
- [x] README son halini aldı: kurulum, mimari, denenenler, bilinen sınırlamalar
- [x] `ai-sessions/`: ham kayıtlar maskelendi, `README.md` yazıldı
- [x] Teslimi hazırlayan oturumun (`b55f3878`) kaydı yeniden kopyalandı (30 Aralık; sonra bir şey değişirse tekrar kopyalanır)
- [x] Temiz klonda `docker compose up` ve `make test` geçti (30 Aralık, `.env` olmadan, önbelleksiz derlemeyle)
- [x] (elle) Alper uygulamayı gerçek Claude ile denedi: Bursa kampanyası `completed` oldu (26 SMS, 31 email). "25 indirim" reddedildi, "%25" ve "300 TL" yazınca metinler geldi (Karar 5)
- [x] Bütün commit'lerde key ve kişisel bilgi tarandı, eşleşme çıkmadı (30 Aralık)
- [x] Alper `make test`'i kendi bilgisayarında çalıştırdı: 14 Go paketi ve 9 ekran testi dosyası geçti (30 Aralık)
- [x] Repo public yapıldı, giriş yapmadan açıldığı görüldü (30 Aralık)

## Kapsam dışı
Zamanlanmış gönderim, A/B, dile göre içerik, CI, onaydan sonra "Durdur" butonu.

## Konuşulacak fikirler
Yeni fikirler ait olduğu adımla buraya yazılır, o adıma gelince konuşulur.

Şu an bekleyen fikir yok.
