# Plan

**Şu an buradayız:** Kararlar tamam (`DECISIONS.md`). Adım 1, iskelet, bitti ve commit'lendi. Sıradaki iş: Adım 2, tablolar ve sahte kullanıcılar. Koda başlamadan önce aşağıdaki "Konuşulacak fikirler"de Adım 2'ye bak.

Kutu, ancak testin gerçek çıktısı görülünce işaretlenir.

## Adımlar

### 1. İskelet
Postgres, hazırlık adımı, `api`, iki `worker`, mock provider ve `make test`.
- [x] `.env` olmadan `docker compose up` ile hepsi açılır, sağlık kontrolü geçer
- [x] Mock'un kullanıcısı `composer` veritabanına, uygulamanın kullanıcısı `mock_provider`'a bağlanamaz
- [x] Postgres kapanınca servisler çökmez, artan aralıklarla dener ve geri gelince toparlanır
- [x] `make test` yalnızca Docker ile çalışır

### 2. Tablolar ve sahte kullanıcılar
Birkaç bin kişi (alanlar Karar 4'te), sepet ve alışveriş olayları, farklı kanal izinleri.
- [ ] İkinci açılışta veri çoğalmaz

### 3. Kitle kuralı
Doğrulama, SQL kurma, kanal başına sayı.
- [ ] Küçük kullanıcı tablosunda doğru kişiler seçilir (hiç alışveriş yapmayan, sepetten önce alışveriş yapan, sık alışveriş yapan, tam sınır günündeki)
- [ ] Yaş sınırının iki ucundaki kişi seçilir; doğum tarihi boş olan yaş koşuluna, cinsiyeti belirtilmemiş olan cinsiyet koşuluna girmez
- [ ] 18'den küçük, ters (`min` > `max`) ve sınırsız yaş koşulu ile bilinmeyen cinsiyet değeri reddedilir
- [ ] Boş kural, bilinmeyen alan ve SQL denemesi reddedilir

### 4. Mock provider
Hata, gecikme, 429, kabul edip bağlantıyı koparma.
- [ ] Aynı anahtarla gelen iki istek tek kabul sayılır, yeniden başlatmadan sonra da

### 5. Onay ve kuyruk
- [ ] Aynı anda gelen 10 onay kişi ve kanal başına tek mesaj oluşturur
- [ ] Ekrandaki kanal sayıları, veri değişmediyse oluşan mesaj sayısına eşittir
- [ ] Eski sürümün onayı ve `confirm_all` olmadan "herkes" onayı reddedilir
- [ ] Onaydan sonra düzenleme ve yeniden üretme reddedilir

### 6. Worker
Sahiplik, hız sınırı, retry, izin.
- [ ] İki worker'da çift gönderim yok, herhangi bir 1 saniyede kanal başına en fazla 100 istek
- [ ] Kabul edip kopan mesaj tek kabulle `sent` olur
- [ ] Worker göndermeden önce ve gönderip yazamadan ölünce iş devralınır
- [ ] Yavaş kalan eski worker'ın sonucu yazılmaz
- [ ] Normal kapanışta worker elindeki işi bitirir
- [ ] `Retry-After` saniye ve tarih olarak, `message` ve `account` kapsamıyla çalışır; ikisinde de söylenen süreden erken istek gitmez
- [ ] Süre dolunca `unknown` ve `failed` doğru ayrılır, worker'ı çökerten mesaj sonsuza kadar dönmez
- [ ] İzin çekilince yeni istek gitmez
- [ ] Kampanya sonunda `completed` olur

### 7. LLM
Mock LLM, Haiku 5.5, içerik kontrolü, akış.
- [ ] Bozuk JSON, 161 karakterlik SMS, bilinmeyen değişken ve `{{first_name}}'e` bir kez düzelttirilir, yine geçmezse kaydedilmez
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
- Toplam deneme, tekrar deneme ve 429 sayısı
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

- **Adım 2:** Kullanıcı sayısı, izinlerin ve olayların dağılımı. İsmi, doğum tarihi veya cinsiyeti boş, izni olmayan ve sınır günündeki kişiler de olmalı.
- **Adım 6:** 401/403 yüzünden duran kanal nasıl yeniden açılacak? Karar 6 durdurmayı söylüyor, açmayı söylemiyor. O sırada kampanya `sending` durumunda kalır.
- **Adım 7:** Claude isteğinin zaman aşımı kaç saniye olacak?
- **Adım 7:** Brief "gençler" deyip yaş vermezse Claude bir aralık mı önersin, pazarlamacıya mı sorulsun?
- **Adım 8:** `/metrics` JSON mu, Prometheus biçimi mi?
