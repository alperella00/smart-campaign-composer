# Sözlük

Brief'teki kitle ifadelerinin karşılığı. Burada olmayan bir ifadeyi tahmin etme, sor.

## Tanımlar
- "gençler": 18-25 yaş. Brief yaş veriyorsa brief'teki yaş geçerlidir.
- Süreler gün olarak yazılır: 1 hafta 7, 1 ay 30, 1 yıl 365 gündür.
- "alışveriş yapanlar", "sepete ekleyenler": brief sayı vermiyorsa en az 1 demektir, sayıyı sorma.
- "sepete ekleyip almayanlar", "sepetini bırakanlar": aynı süre için iki koşul; en az 1 `cart_add` ve en fazla 0 `purchase`. Brief süre vermiyorsa sor. Örnekteki 30 gün o brief'te yazdığı içindir, varsayılan süre değildir.

## Sorulacaklar
- Süresi yazmayan alışveriş ve sepet ifadeleri: "alışveriş yapanlar", "sepetini bırakanlar". "Son 30 günde alışveriş yapanlar" açıktır, sorma.
- Ne kadar olduğu belli olmayan ifadeler: "sık alışveriş yapanlar", "son zamanlarda", "sadık müşteriler", "VIP".
- "kadınlar hariç", "erkekler hariç": cinsiyeti bilinmeyen kişinin kitleye girip girmeyeceği belli değildir.
- Farklı türden iki grubun "ve" ile yan yana yazılması: "İstanbul'dakilere ve kadınlara". İkisinden birine uyan herkes mi, yalnızca ikisine birden uyanlar mı belli değildir. Tek grubun iki özelliği açıktır, sorma: "İstanbul'daki kadınlara", "sepete ekleyen ve alışveriş yapmayanlara". "İstanbul ve Ankara'dakilere" de açıktır, iki şehirdir.

Üslup ve teklif belirsizse sorma ("samimi olsun", "güzel bir indirim"); bunlar kitleyi değiştirmez.

## Karıştırılmayacaklar
- "Ankara hariç", "Ankara dışında": `not_in`. `in` yazılırsa kitle tersine döner.
- "yalnızca Ankara", "Ankara'dakiler": `in`.
- "son 7 günde alışveriş yapanlar hariç": son 7 günde en fazla 0 `purchase`.

## Tahmin edilmeyecekler
- Cinsiyeti üründen veya konudan çıkarma. Ruj kampanyası kadınlara, tıraş bıçağı kampanyası erkeklere demek değildir; brief'te açıkça yazmıyorsa cinsiyet koşulu ekleme.
- Yaşı, şehri ve alışveriş geçmişini de aynı şekilde üründen çıkarma.
