# AI oturumlarının kayıtları

Bu klasörde case boyunca Claude ile yapılan bütün çalışma oturumlarının ham `.jsonl` kayıtları var. Dosya adları Claude Code'un verdiği adlardır. Her `.jsonl`'in yanındaki aynı adlı klasörde o oturumun alt ajanlarının kayıtları durur (`subagents/`).

## Oturumlar

Saatler Türkiye saatidir. Kayıtların içindeki saatler UTC'dir, 3 saat geridedir.

| Oturum | Zaman | Konu | Alt ajan |
|---|---|---|---|
| `5925cbdf` | 24 Ara 22:57 - 28 Ara 00:52 | Yan sohbet: case'i ilk okuma, araştırma raporu, Adım 7'ye kadar kararları tartışma | yok |
| `9e80b07f` | 25 Ara 11:15 - 27 Ara 02:23 | İlk 12 karar, belgeler, projenin iskeleti | yok |
| `a8f20a0b` | 27 Ara 13:06 - 15:33 | Sahte kullanıcılar, kitle kuralı, mock provider, onay, worker kararları | 14 |
| `3ed06ffa` | 27 Ara 15:33 - 18:30 | Worker, Claude'un süre ve tekrar kararları | 1 |
| `9179b9c7` | 27 Ara 18:30 - 19:58 | Belirsiz brief'ler, sözlük, hariç tutulan şehirler, "Ne değişsin?" | yok |
| `610dd378` | 27 Ara 19:58 - 28 Ara 00:59 | Claude istemcisi, mock LLM, metin üretimi, `/metrics` | 3 |
| `5b288ea3` | 28 Ara 22:54 - 29 Ara 00:49 | Yan sohbet: ekranların düzeni | 2 |
| `7bd24942` | 28 Ara 22:54 - 29 Ara 01:23 | Ekran testleri, brief, kitle ve metin ekranları | yok |
| `b55f3878` | 29 Ara 01:24 - teslim | Onay ve gönderim ekranları, eval, çökme denemesi, teslim | 1 |

`b55f3878` teslimi hazırlayan oturumdur. Kaydı en son kopyalandı; kendi kopyalanmasından sonraki birkaç adımı içeremez.

30 Aralık'ta açılıp hiç mesaj yazılmadan kapanan bir oturum (`6ade4acd`) eklenmedi, içinde konuşma yok.

## Nasıl çalışıldı

- **Yan sohbetler:** Kod ana oturumlarda yazıldı. Bazı kararlar aynı anda açık duran iki yan sohbette (`5925cbdf`, `5b288ea3`) tartışıldı, cevaplar oradan ana oturuma taşındı. Bu yüzden ana oturumlardaki bazı mesajlar Claude ile hazırlanmıştır.
- **Hazır promptlar:** Araştırmanın promptunu ve ilk ana oturumun açılış mesajını da `5925cbdf`'te Claude yazdı.
- **Araştırma:** Case'in başında claude.ai'da bir deep research yapıldı. [Sohbetin paylaşım linki](https://claude.ai/share/d904e400-2d70-4e6c-a118-1f45f1e61d77). Raporun itirazlardan sonra 25 Aralık'ta düzeltilmiş hali [`arastirma.md`](arastirma.md) dosyasındadır. Oradaki seçimler öneri sayıldı; verilen kararlar [`DECISIONS.md`](../DECISIONS.md)'dedir.
- **Özetler:** Uzun oturumlarda Claude Code, bağlam dolunca konuşmayı kendisi özetleyip devam eder. Kayıtlardaki özetler budur, sonradan eklenmedi. Öncesindeki konuşma da dosyada durur.

## README'deki denemelerin kanıtı

Satır numaraları `b55f3878-503e-4015-bc0d-88f8f140ba19.jsonl` dosyasınındır.

| Deneme | Satır |
|---|---|
| Çökme denemesi: kesintileri yapan betik ve çıktısı | 1441, 1448 |
| "Kadınlara ve gençlere" brief'inin 10 kez sorulması | 1912, 1919 |
| İzmir mağazası brief'i | 2063, 2064 |

Eval turlarının ham istek ve cevapları [`docs/eval/`](../docs/eval) altındadır.

## Neler maskelendi

Kayıtlar bir betikle maskelendi, elle düzenlenmedi. Hiçbir satır silinmedi veya özetlenmedi. Maskelenen yerler `[maskelendi: …]` diye görünür:

| Görünen | Yerine geçtiği |
|---|---|
| `e-posta` | Kişisel e-posta adresi |
| `hesap` | Claude hesabının ve kurumunun kimlik numaraları |
| `[kullanıcı]` | Bilgisayardaki kullanıcı adı, dosya yollarında geçer |
| `bu case'le ilgisi olmayan özel notlar` | Başka projelere ait notlar ve maskeleme sırasında bu notları listeleyen kontrol çıktıları |
| `başka proje`, `başka şirket`, `başka kişi`, `özel konu` | Aynı notlarda geçen adlar ve konular |

Özel notlar konuşulmadan kayda girdi: yan sohbetler başka projelerin de durduğu bir klasörden açılmıştı ve Claude Code o klasörün notlarını her oturuma kendiliğinden ekler.

API key hiçbir kayıtta geçmiyor; key'in kendisi aranarak kontrol edildi.
