# Smart Campaign Composer

Pazarlamacının doğal dille yazdığı kampanya isteğini Claude ile hedef kitleye ve SMS/email metnine çeviren, insan onayından sonra kuyruk üzerinden mock provider'a gönderen ve durumu canlı gösteren uygulama. Go, PostgreSQL, Vue.

## Önce oku
- `PLAN.md`: nerede kaldığımız, sıradaki adım, bitirme testleri.
- `DECISIONS.md`: kararlar, gerekçeler, elenen alternatifler. Bir kararı değiştirmeden önce ilgili bölümü oku.
- `docs/case.md`: istenen iş.

## Komutlar
Makinede yalnızca Docker gerekir. `.env` gerekmez.

- `docker compose up --build`: her şeyi açar. API `http://localhost:8080`, port doluysa `APP_PORT=8090 docker compose up --build`
- `make test`: önce ekran testleri (`vue-tsc`, Vitest), sonra `go vet`, `errcheck` ve `-race` ile Go testleri; ayrı ve geçici bir Postgres kullanır
- `make samples`: API bilerek değişince ekran testlerinin örnek cevaplarını (`web/testdata/replies.ts`) gerçek API'den yeniden yazar
- `make eval`: 26 brief'i sorar, okunacak raporu ve ham kaydı `docs/eval/`'e yazar. `.env`'deki key'i kullanır, yaklaşık 65 istek gider; key'siz denemek için `ANTHROPIC_API_KEY= make eval`
- `docker compose ps`: servislerin durumu
- `docker compose down`: kapatır, veriyi korur. `docker compose down -v` veriyi de siler

`docker/postgres/init.sh` yalnızca boş volume ile çalışır; değişirse `down -v` gerekir.

## Mimari
- **Tarayıcı (Vue)** yalnızca `api` ile konuşur.
- **`api`** tarayıcıya ekranı ve HTTP API'yi sunar. Claude ile konuşan tek parçadır (key yoksa mock LLM). Kuralı ve metni doğrular, onayda mesajları Postgres'e yazar. Provider'a istek atmaz.
- **`worker` (iki tane)** Postgres'ten iş alır, mock provider'a HTTP ile gönderir, sonucu Postgres'e yazar. `api` ile doğrudan konuşmaz; ortak noktaları veritabanıdır.
- **`mock-provider`** SMS/email sağlayıcısını taklit eder. Yalnızca kendi `mock_provider` veritabanını görür.
- **`postgres`** hem veri hem kuyruktur. Kuyruk ayrı bir tablo değil, `messages` satırlarıdır. Portu dışarı açılmaz.
- **`setup`** her açılışta bir kez çalışıp biter; `api` ve `worker` onu bekler.

Akış: brief → kural → doğrulama ve kişi sayısı → metin → insan onayı → `messages` → worker → provider → dashboard.

## Klasör yapısı
- `cmd/`: programların başlangıç noktaları: `setup` (bir kez çalışan hazırlık), `api`, `worker`, `mockprovider`, `eval`
- `internal/backoff`: artan aralıkla bekleme, `Retry-After` başlığını okuma
- `internal/database`: Postgres bağlantısı, kopunca yeniden deneme
- `internal/service`: ortak servis parçaları: ayar, `/healthz`, `/readyz`, düzgün kapanma
- `internal/migrations`: tabloları kuran kod; SQL dosyaları `composer/` ve `mockprovider/` altında
- `internal/mockprovider`: mock provider'ın HTTP cevabı, hata planı, kendi hız sınırı
- `internal/api`: tarayıcının konuştuğu HTTP adresleri, `/metrics` ve derlenmiş ekran (`web.go`)
- `internal/audience`: kitle kuralını doğrular, SQL'e çevirir, kanal başına kişi sayar
- `internal/campaign`: taslağı düzenler, üretim kilidini alıp bırakır, metni kontrol edip doldurur, onayda mesajları yazar, ekranın okuduğu güncel hali (`view.go`), önizleme kişilerini (`preview.go`) ve son kampanyaları (`recent.go`) döner
- `internal/llm`: Claude'a isteği kurup gönderir, geçici hatada tekrar dener, cevabı okuyup doğrular; key yokken yerine geçen mock (`mock.go`, `mock_text.go`); talimatlar (`kitle.md`, `metin.md`), sözlük (`sozluk.md`) ve cevap şemaları ayrı dosyalardadır; Claude işlerini ve sürelerini sayar (`stats.go`)
- `internal/eval`: brief'ler ve doğru cevapları (`briefler.json`), onları API'den geçiren tur (`eval.go`), Claude'a giden istekleri kaydeden parça (`recorder.go`), rapor (`report.go`)
- `internal/claudetest`: testlerdeki sahte Claude'un akan cevabı
- `internal/queue`: mesajı kuyruktan alır, hız sınırından yer ayırır, göndermeden önceki son kontrolü yapar, sonucu yazar, gönderilmeyeni geri bırakır
- `internal/worker`: kuyruğu provider'a bağlayan döngü, düzgün kapanış
- `internal/provider`: provider'a HTTP isteği atar, cevabı yorumlar
- `internal/city`: 81 il, nüfusları ve yazım farkını gideren arama
- `internal/seed`: 5.000 sahte kullanıcı ve alışveriş geçmişi
- `internal/dbtest`: testlerin ortak veritabanı yardımcıları (boş şema, kesinti taklidi)
- `web/`: Vue ekranı. `src/api.ts` API ile konuşan tek dosyadır, `testdata/` ekran testlerinin örnek cevaplarıdır. Yazı tipi dahil her şey uygulamanın içinden gelir
- `docker/postgres/init.sh`: iki veritabanı ve birbirine bağlanamayan iki kullanıcı
- `.env.example`: isteğe bağlı ayarlar
- `ai-sessions/`: Claude ile yapılan oturumların maskelenmiş ham kayıtları, araştırma raporu; ne olduğu `README.md`'sinde
- `docs/`: case metni, gerçek Claude denemesinin çıktısı, eval raporları (`eval/`)
- `.claude/agents/test-fikirleri.md`: konuşulan konu için test fikri üreten, yalnızca okuyan alt ajan

Yeni klasörler oluştukça buraya eklenir.

## Bozulmaması gereken kurallar
- LLM çıktısı doğrulanmadan kullanılmaz ve hiçbir zaman SQL olarak çalıştırılmaz. SQL'i kod kurar, değerler parametre olarak gider.
- İnsan onayı olmadan gönderim başlamaz. Onaydan sonra kural, metin ve alıcılar değişmez.
- İzin, sahiplik ve kanalın durup durmadığı her gönderim denemesinden hemen önce birlikte kontrol edilir.
- Idempotency key `messages.id`'dir ve hiçbir denemede değişmez.
- Sahipliğini kaybeden worker istek atamaz ve mesajın durumunu değiştiremez; geç cevabı kendi deneme satırına yazar. Tek istisna: kanalı durduran cevap geç gelse de kanalı durdurur. Kontrol worker adıyla değil, her alışta artan `claim_no` ile yapılır.
- Deneme satırı provider'a istek gitmeden önce açılır. Sonucu boş kalan deneme belirsizdir.
- Provider'a HTTP çağrısı veritabanı transaction'ı içinde yapılmaz.
- Tekrar denemeler dahil her gönderim isteği kanalın ortak hız sınırından geçer. Go'nun HTTP istemcisinin kendi tekrarı bu yüzden kapalıdır (Karar 6).
- Uygulama mock provider ile yalnızca HTTP üzerinden konuşur, veritabanına bakmaz.
- Sahte veri, kişi sayımı ve onay hesap anını parametre alır, içeride saat okumaz. Yaş Türkiye takvimine göre, yalnızca Postgres'te hesaplanır. Kuyruk ve hız sınırı veritabanı saatini kullanır.
- Uygulanmış migration dosyası değiştirilmez, değişiklik yeni numaralı dosyayla yapılır.
- Veritabanına ulaşılamaması process'i düşürmez, artan aralıklarla yeniden denenir.
- API key repoya, loga ve frontend'e girmez. Testler key istemez.

## Koda başlamadan önce
- Karar verilmemiş bir konu varsa kod yazmadan önce sor. Seçenekleri, artı ve eksilerini ve önerini söyle, cevabı bekle. Varsayımla ilerleme.
- `PLAN.md`'deki "Konuşulacak fikirler"de o adıma ait madde varsa önce onu konuş.
- `DECISIONS.md` cevabı veriyorsa tekrar sorma, ona uy. İki karar çelişiyorsa birini kendin seçme, sor.

## Karar değişince
Aynı konu birden çok yerde geçer. Bir karar değiştiğinde veya netleştiğinde aynı commit'te:
- Anahtar kelimeyi bütün belgelerde ara (örnek: `grep -n "Retry-After" *.md`) ve eski ifadeyi her yerde düzelt.
- "Açık", "netleşecek" diye bırakılmış notu kapat.
- Yeni kurala karşılık gelen testi `PLAN.md`'ye ekle.
- "Asla", "en fazla", "her zaman" gibi kesin ifadelerin başka bir cümleyle çelişmediğini kontrol et.

## Çalışma düzeni
- Her parça testiyle biter. Kutu, ancak testin çıktısı görülünce işaretlenir.
- Parça bitince aynı commit'te `PLAN.md` ve değiştiyse `CLAUDE.md` ile `README.md` güncellenir.
- Bu dosyaya yalnızca var olan klasörler ve çalıştığı görülmüş komutlar yazılır.
- Commit geçmişi yeniden yazılmaz.
