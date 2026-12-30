# Smart Campaign Composer

Pazarlamacı ne istediğini yazar; Claude hedef kitleyi ve SMS/email metnini önerir, insan onaylar, sistem gönderir ve durumu canlı gösterir. Gerçek kimseye mesaj gitmez, gönderim mock provider'a yapılır.

## Çalıştırma

Yalnızca Docker gerekir, `.env` dosyası gerekmez.

```sh
docker compose up --build   # uygulamayı açar: http://localhost:8080
make test                   # ekran ve Go testleri, ayrı ve geçici bir veritabanıyla
make eval                   # 26 brief'i sorar, cevapları docs/eval/ altına yazar
```

8080 doluysa: `APP_PORT=8090 docker compose up --build`. İsterseniz `.env.example` dosyasını `.env` olarak kopyalayıp portu oradan da değiştirebilirsiniz. Aynı dosyaya `ANTHROPIC_API_KEY` yazarsanız Claude, yazmazsanız mock LLM çalışır.

İlk açılışta tablolar kurulur, 5.000 sahte kullanıcı ve alışveriş geçmişleri yazılır. Uygulamanın hazır olduğu `http://localhost:8080/readyz` adresinden görülür. `docker compose down` veriyi korur, `docker compose down -v` siler.

### İlk deneme

1. "Kime ne göndermek istiyorsun?" kutusuna case'in örneğini yazın: *Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.*
2. Çıkan kitleyi okuyun, kanalları seçin. Kurulum günü 200 kişi eşleşir: 135 SMS, 153 email.
3. "Metinleri üret" deyin. Metinler akarak yazılır; elle düzenleyebilir veya "Ne değişsin?" kutusuna istediğinizi yazabilirsiniz.
4. Önizlemeye bakıp onaylayın. Gönderim ekranı saniyede bir yenilenir; birkaç mesajın başarısız görünmesi mock provider'ın planlı hatasıdır.

## Mimari

```mermaid
flowchart LR
    B[Tarayıcı<br/>Vue] -->|brief, onay| A[api<br/>Go]
    A -->|akan metin, durum| B
    A <-->|kural ve metin| L[Claude<br/>veya mock LLM]
    A -->|onaylanan mesajlar| P[(PostgreSQL<br/>veri ve kuyruk)]
    W[worker x2<br/>Go] <-->|iş al, sonuç yaz| P
    W -->|HTTP| M[mock provider<br/>SMS / email]
```

1. Claude brief'ten bir kural üretir. Backend kuralı doğrular, SQL'i kendisi kurar.
2. Claude metinleri yazar, metin ekrana akar. Pazarlamacı düzenler ve onaylar.
3. Onayla birlikte mesajlar kuyruğa girer. Worker'lar ortak hız sınırıyla gönderir, hata olursa aynı anahtarla yeniden dener.

Kararlar ve elenen alternatifler [DECISIONS.md](DECISIONS.md)'de, klasör yapısı ve bozulmaması gereken kurallar [CLAUDE.md](CLAUDE.md)'de.

## Testler

`make test` önce ekran testlerini, sonra Go testlerini `-race` ile çalıştırır. Go testleri gerçek bir PostgreSQL kullanır: çift gönderim, çöken worker'ın işinin devri, hız sınırı, onaydan sonra çekilen izin ve belirsiz cevaplar orada denenir. Hangi durumun hangi adımda test edildiği [PLAN.md](PLAN.md)'de madde madde yazar. Tarayıcıdaki baştan sona akış ve aşağıdaki çökme denemesi elle yapıldı.

## Sistemin sayıları

```
curl localhost:8080/metrics
```

Mesaj durumları, denemeler, 429'lar, son 10 saniyenin hızı, kuyruktaki en eski mesajın yaşı ve Claude'un süresi Prometheus biçiminde gelir. Örnek satırlar:

```
composer_messages{channel="sms",status="sent"} 3460
composer_send_attempts_total{channel="sms",code="429"} 280
composer_send_requests_per_second{channel="sms"} 94.8
```

Ortalama Claude süresi, `composer_llm_duration_seconds_sum` bölü `_count`'tur.

## Gerçek Claude ile deneme

Uygulamayı gerçek Claude API'siyle (`claude-haiku-5-5`) denedik. Case'in örnek brief'i her seferinde doğru kitleyi çıkardı (200 kişi, 135 SMS, 153 email); kitle ve metin çoğunlukla 1-2,5 saniyede geldi. Çıktılar ve gördüğümüz sorunlar: [docs/gercek-claude.md](docs/gercek-claude.md)

## Eval: Claude ne kadar doğru anlıyor?

`make eval`, doğru cevabı önceden yazılmış 26 brief'i uygulamanın kendi yolundan geçirir ve `docs/eval/` altına bir rapor yazar: çıkan kural, seçtiği kişi sayısı, SMS ve email metni, süre ve token sayısı. Claude'a giden her istek ve gelen ham cevap da aynı adlı `.jsonl` dosyasındadır; API key dosyalara girmez.

- **Puanı araç vermez.** Doğru cevap raporda çıkan cevabın üstünde yazar, bir insan okuyup işaretler. Nedeni Karar 11'de.
- **Brief'lerin 14'ünün cevabı Claude'a verilen talimatta geçer, 12'sininki geçmez.** Ayrı sayılırlar; yalnızca ilk grup sorulsaydı sonuç olduğundan iyi görünürdü.
- **Her brief bir kez sorulur.** Claude aynı brief'e başka bir turda farklı cevap verebilir.
- Komut `.env`'deki `ANTHROPIC_API_KEY`'i kullanır, yaklaşık 65 istek atar. Key yoksa mock LLM cevap verir ve rapor bunun modelin doğruluğunu ölçmediğini yazar. Key varken mock ile denemek için: `ANTHROPIC_API_KEY= make eval`

### Sonuç

29-30 Aralık 2026'da `claude-haiku-5-5` ile dört tur atıldı. İlki ve sonuncusu elle işaretlendi, aradaki ikisi talimatı düzeltmek için kullanıldı:

| | Bilinen brief'ler | Yeni brief'ler | Toplam |
|---|---|---|---|
| [İlk tur](docs/eval/2026-12-29-2308-claude-haiku-5-5.md): kitle doğru | 14 / 14 | 12 / 12 | 26 / 26 |
| İlk tur: metinde uydurma yok | 8 / 9 | 8 / 10 | 16 / 19 |
| [Son tur](docs/eval/2026-12-30-0125-claude-haiku-5-5.md): kitle doğru | 14 / 14 | 12 / 12 | 26 / 26 |
| Son tur: metinde uydurma yok | 8 / 9 | 9 / 10 | 17 / 19 |

16'dan 17'ye çıkmak bir iyileşme kanıtı değildir: her brief turda bir kez sorulur, bu kadar fark şansla da olur.

- **Son turda kalan iki kusur:** brief'te süre yokken "bu hafta" demek ve indirimi "tüm alışverişlerinde" diye genişletmek.
- **İlk turda uydurma sayılan üç metin:** indirimi "seçili alışverişlerinde" diye daraltmak, brief'te sepet yokken "sepetindeki ürünler" demek ve brief'teki şehirleri "ve çevresi" diye genişletmek. "Mağazamıza uğra" uydurma sayılmadı, çünkü Claude'a bir mağaza için yazdığı söylenir.
- **Sonra talimat düzeltildi:** Şehir yalnızca kitleyi seçiyorsa metinde geçmesin istendi (Karar 8). Şehir geçen metin 8'den [ikinci turda](docs/eval/2026-12-30-0106-claude-haiku-5-5.md) 2'ye, [üçüncüde](docs/eval/2026-12-30-0117-claude-haiku-5-5.md) ve son turda 3'e indi, sıfırlanmadı. Şehrin mesajın konusu olduğu "İzmir'de yeni açılan mağazamızı İzmir'deki müşterilere duyur" brief'i ayrıca bir kez soruldu, şehir metinde doğru şekilde geçti ([kaydı](ai-sessions/README.md#readmedeki-denemelerin-kanıtı)).
- **Claude aynı brief'e her seferinde aynı cevabı vermez.** "Kadınlara ve gençlere" brief'ini iki turda sordu, üçüncüde sormadan "kadın + 18-25 yaş" yaptı. Sözlüğe kural eklendi (Karar 4); ardından aynı brief 10 kez ayrıca, bir kez de son turda soruldu, hepsinde sordu ([kaydı](ai-sessions/README.md#readmedeki-denemelerin-kanıtı)). Bu olasılığı azaltır, sıfırlamaz.
- **SMS'in ilk harfi** çoğunlukla 1 saniye içinde gelir. Claude yazmadan önce düşünürse 2-5 saniye sürer.

## Mock provider'ın hataları

Hatalar bilerek sabittir, rastgele değildir: kimin hangi hatayı alacağı kanal ve alıcıdan hesaplanır. Böylece bir hata tekrar üretilebilir ve ekrandaki sayılar beklenenle karşılaştırılabilir. Mesajların yaklaşık %8'i ilk denemede 429, %5'i 500 alır, %5'i yavaş cevap alır, %2'sinde bağlantı kabulden sonra kopar, %1'i kalıcı olarak reddedilir. Case'in örnek brief'inde bu, 288 mesajda 16 tane 429, 17 tane 500, 10 yavaş cevap, 9 kopma ve 3 kalıcı ret demektir. Ayrıntısı Karar 15'te.

## Çökme denemesi

29 Aralık 2026'da mock LLM ile herkese giden bir kampanya onaylandı (3.500 SMS, 3.750 email) ve gönderim sürerken üç kesinti yapıldı:

| Onaydan sonra | Ne yapıldı |
|---|---|
| 5. saniye | Bir worker `SIGKILL` ile öldürüldü, 18. saniyede elle geri açıldı |
| 12. saniye | Mock provider yeniden başlatıldı |
| 24. saniye | PostgreSQL `SIGKILL` ile öldürüldü, 28. saniyede geri açıldı |

Kampanya 62 saniyede tamamlandı (kesintisiz bir denemede 50 saniye sürmüştü):

- 7.170 mesaj gönderildi, 80'i mock'un kalıcı reddi yüzünden başarısız oldu. Kesintisiz denemeyle aynı sayılar.
- Uygulamanın "gönderildi" dediği 7.170 mesajla provider'ın kabul ettiği 7.170 mesaj birebir aynı. Hiçbir alıcıya aynı kanaldan ikinci mesaj kabul edilmedi.
- Hiçbir 1 saniyelik aralıkta bir kanaldan 99'dan fazla istek çıkmadı.

Denemenin betiği ve çıktısı [`ai-sessions/`](ai-sessions/README.md#readmedeki-denemelerin-kanıtı) kayıtlarındadır.

## Bilinen sınırlamalar

- "Tam bir kez gönderim" garantisi yoktur. Tekrarları provider, mesajın değişmeyen anahtarıyla eler; anahtarı desteklemeyen bir provider'da bu koruma olmaz.
- 15 dakikadan uzun provider kesintisinde denenmiş mesajlar `failed` veya `unknown` olur.
- Provider hesabın tamamı için uzun bir `Retry-After` verirse kanal o süre boyunca durur.
- Kampanyalar her kanalda onay sırasıyla gider. Büyük kampanyadan sonra onaylanan küçük kampanya onu bekler; 5.000 SMS yaklaşık 53 saniye sürer.
- En fazla 5 worker çalıştırılabilir (`--scale worker=5`); fazlasında Postgres'in bağlantı sınırı dolar. Hızı kanalın ortak sınırı belirlediği için worker eklemek gönderimi hızlandırmaz.
- Son izin kontrolüyle isteğin çıkışı arasındaki çok kısa sürede çekilen izin o mesajı durduramaz.
- Farklı alanlar arasında VEYA kuran brief'ler desteklenmez ("İstanbul'da olan veya son 7 günde alışveriş yapan").
- "Kadınlara ve gençlere" gibi iki grubu "ve" ile bağlayan brief sorulur. Claude nadiren sormadan "genç kadınlar" diye daraltabilir ve kod bunu yakalamaz; onaydan önce kitle satırını okuyun. Sorarken bazen aracın yazamadığı bir örnek de önerebilir.
- Kitle kuralı ekranda elle düzenlenemez, brief değiştirilip yeniden çıkarılır. Claude reddeder veya çalışmazsa yeni kampanya kitle aşamasında ilerleyemez; metin aşamasında ise metin elle yazılabilir.
- Yeni kampanyada çift tıklamayı yalnızca buton önler. Aynı brief iki sekmeden gönderilirse iki taslak açılır; onaylanmayan taslak mesaj göndermez.
- Key olmadan çalışan mock LLM dil anlamaz, anahtar kelime arar; kuralı brief'le karşılaştırın. Tanımadığı bir koşul ("öğrenciler" gibi) kurala girmez, "kadınlara ve gençlere" brief'ini "genç kadınlar" diye, "İstanbul'da açılan mağazamızı tüm müşterilere duyur" brief'ini "İstanbul'dakiler" diye okur. Ekran bunun için uyarır.
- "Hariç" yalnızca şehirde desteklenir ("Ankara hariç"). "Kadınlar hariç" gibi istekler sorulur.
- Kod, Claude'un uydurduğu indirim oranını ve linki reddeder; cümleyle eklenen bilgiyi yakalayamaz. Gerçek denemede "tüm siparişinde %30", "bu hafta" ve "özenli işçilik" gibi brief'te olmayan ifadeler çıktı. Kitleyi seçen şehri veya süreyi de bazen metne yazar, "sen" ile "siz"i karıştırabilir. Bunun için onaydan önce metni okuyun.
- Kitle; şehir, yaş, cinsiyet, sepete ekleme ve alışveriş sayısına göre seçilir. Harcama tutarına göre seçilemez.
- `/metrics`'teki Claude sayıları `api`'nin hafızasındadır, yeniden başlayınca sıfırlanır. Çöken bir worker'ın sonucu hiç yazılmamış denemesi deneme sayaçlarında görünmez.
- İzinlerin yalnızca güncel hali tutulur, ne zaman verildiği veya çekildiği saklanmaz.
- Sahte veri kurulum gününe göre yazılır ve eskir. Ölçtük: örnek brief kurulum günü 200, 14 gün sonra 190, 31 gün sonra 0 kişi bulur. "Son 7 gün" diyen hali 7 gün sonra 0'a iner. `docker compose down -v` taze veri kurar, ama kampanyaları da siler.
- İndirim oranı brief'te `%30`, `30%`, `yüzde 30` veya `yuzde 30` diye yazılmalıdır. `30 %` (boşluklu), "yüzde otuz" ve yüzde mi TL mi belli olmayan "30 indirim" tanınmaz; Claude'un metnindeki doğru oran da "brief'te yok" sayılıp reddedilir.
- TL olarak yazılan indirimi ("300 TL") kod denetlemez, tutarın doğru yazıldığını onaydan önce okuyun.
- 160 sınırı karakter sayısıdır. Gerçek operatörde Türkçe karakterler SMS'i birden çok parçaya bölebilir.
- İçerik yalnızca Türkçedir.
- `compose.yml`'deki veritabanı şifreleri yerel kurulum içindir ve açıktadır. Postgres portu dışarı açılmaz.

## Yapılmayanlar

Bilerek kapsam dışında bıraktıklarımız ve ilk eklenecekler:

- Case'in bonus maddeleri: zamanlanmış gönderim, A/B testi, dile göre içerik, CI.
- Kullanıcı girişi ve yetki yoktur; sayfayı açabilen herkes kampanya onaylayabilir. Gerçek kullanımda ilk eklenecek budur.
- Onaydan sonra gönderimi durduran bir buton yoktur.
- Sonucu belirsiz kalan mesaj provider'a sorulmaz, `unknown` olarak kalır.
- Baştan sona akış için otomatik tarayıcı testi yoktur.
