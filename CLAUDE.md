# Smart Campaign Composer

Pazarlamacının doğal dille yazdığı kampanya isteğini Claude ile hedef kitleye ve SMS/email metnine çeviren, insan onayından sonra kuyruk üzerinden mock provider'a gönderen ve durumu canlı gösteren uygulama. Go, PostgreSQL, Vue.

## Önce oku
- `PLAN.md`: nerede kaldığımız, sıradaki adım, bitirme testleri.
- `DECISIONS.md`: kararlar, gerekçeler, elenen alternatifler. Bir kararı değiştirmeden önce ilgili bölümü oku.
- `docs/case.md`: istenen iş.

## Komutlar
Henüz çalışan komut yok. Komutlar çalıştırılıp görüldükçe buraya eklenir.

## Klasör yapısı
- `docs/`: case metni

Kod klasörleri oluştukça buraya eklenir.

## Bozulmaması gereken kurallar
- LLM çıktısı doğrulanmadan kullanılmaz ve hiçbir zaman SQL olarak çalıştırılmaz. SQL'i kod kurar, değerler parametre olarak gider.
- İnsan onayı olmadan gönderim başlamaz. Onaydan sonra kural, metin ve alıcılar değişmez.
- İzin, her gönderim denemesinden hemen önce kontrol edilir.
- Idempotency key `messages.id`'dir ve hiçbir denemede değişmez.
- Sahipliğini kaybeden worker sonuç yazamaz.
- Provider'a HTTP çağrısı veritabanı transaction'ı içinde yapılmaz.
- Tekrar denemeler dahil her gönderim isteği kanalın ortak hız sınırından geçer.
- Uygulama mock provider ile yalnızca HTTP üzerinden konuşur, veritabanına bakmaz.
- Veritabanına ulaşılamaması process'i düşürmez, artan aralıklarla yeniden denenir.
- API key repoya, loga ve frontend'e girmez. Testler key istemez.

## Çalışma düzeni
- Her parça testiyle biter. Kutu, ancak testin çıktısı görülünce işaretlenir.
- Parça bitince aynı commit'te `PLAN.md` ve değiştiyse `CLAUDE.md` ile `README.md` güncellenir.
- Bu dosyaya yalnızca var olan klasörler ve çalıştığı görülmüş komutlar yazılır.
- Commit geçmişi yeniden yazılmaz.
