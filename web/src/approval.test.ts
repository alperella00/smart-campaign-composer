import { enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import { replies } from '../testdata'
import type { CampaignView } from './api'
import { box, brief, button, card, channel, open } from './test-helpers'

enableAutoUnmount(afterEach)
beforeEach(() => history.replaceState(null, '', '/'))
afterEach(() => vi.unstubAllGlobals())

const { ready, rejected } = replies
const saved = ready.body
const reach = { matched: 200, sms: 135, email: 153, total: 5000, everyone: false }
const reply = (body: Partial<CampaignView> = {}) => ({ status: 200, body: { ...saved, reach, ...body } })
const everyone = reply({ rule: { audience: 'all', conditions: [] }, reach: { matched: 5000, sms: 3408, email: 3842, total: 5000, everyone: true } })
const approved = { status: 200, body: { ...replies.approved.body, campaign_id: saved.id } }
const approval = (body: object) => ({ method: 'POST', path: `/api/campaigns/${saved.id}/approve`, body })

const before = (page: VueWrapper) => page.get('#onay').text()
const approve = (page: VueWrapper) => button(page, 'Onayla ve gönder')
const closed = (page: VueWrapper) => approve(page).element.disabled
const question = (page: VueWrapper) => page.find('[aria-label="Son onay"]')
const preview = (page: VueWrapper) => page.get('[aria-labelledby=preview]')

describe('iki adımlı onay', () => {
  test('"Onayla ve gönder" istek atmaz, sayıyı yazar; "Gönder" çift tıklamada da tek istek atar', async () => {
    const { api, page } = await open(reply())
    expect(before(page)).toContain('Metinler kontrolden geçti')
    expect(before(page)).not.toContain('Onay kapalı')
    expect(page.get('[aria-current]').text()).toBe('Onay')
    const focus = vi.spyOn(HTMLElement.prototype, 'focus')
    await approve(page).trigger('click')
    expect(focus.mock.contexts).toEqual([button(page, 'Vazgeç').element]) // ikinci Enter göndermez
    focus.mockRestore()
    expect(question(page).text()).toContain('135 SMS ve 153 email gidecek, geri alınamaz')
    expect(closed(page)).toBe(true) // çift tıklamanın ikincisi boşa gider
    expect(api.calls).toHaveLength(1)

    const send = button(page, 'Gönder')
    void send.trigger('click')
    await send.trigger('click')
    expect(api.calls.slice(1)).toEqual([approval({ version: 3, confirm_all: false })])
    expect(button(page, 'Gönderiliyor…').element.disabled).toBe(true)

    await api.answer(approved)
    expect(page.find('#brief').exists()).toBe(false)
    expect(page.get('[aria-current]').text()).toBe('Gönderim')
    expect(page.text()).toContain('Bu kampanya onaylandı')
  })

  test('"Vazgeç" istek atmadan geri döner', async () => {
    const { api, page } = await open(reply())
    await approve(page).trigger('click')
    await button(page, 'Vazgeç').trigger('click')
    expect(question(page).exists()).toBe(false)
    expect(closed(page)).toBe(false)
    expect(api.calls).toHaveLength(1)
  })

  test('yalnızca seçilen kanalın sayısı yazar', async () => {
    const { page } = await open(reply({ send_sms: false }))
    await approve(page).trigger('click')
    expect(question(page).text()).toMatch(/^153 email gidecek/)
  })

  test('metin değişince adım kapanır, eski haline dönülünce kendiliğinden açılmaz', async () => {
    const { page } = await open(reply())
    await approve(page).trigger('click')
    await box(page, 'sms_body').setValue('Başka metin')
    expect(question(page).exists()).toBe(false)
    expect(closed(page)).toBe(true)
    await box(page, 'sms_body').setValue(saved.sms_body)
    expect(question(page).exists()).toBe(false)
    expect(closed(page)).toBe(false)
  })

  test('kanal seçimi değişince adım kapanır', async () => {
    const { api, page } = await open(reply())
    await approve(page).trigger('click')
    await channel(page, 'SMS').setValue(false)
    expect(question(page).exists()).toBe(false)
    expect(closed(page)).toBe(true) // seçim henüz kaydedilmedi
    await api.answer(reply({ send_sms: false, version: 4 }))
    expect(question(page).exists()).toBe(false)
    expect(closed(page)).toBe(false)
  })

  test('cevap yolda kaybolursa taslak durur, tekrar basınca aynı sürüm gider', async () => {
    const { api, page } = await open(reply())
    for (const calls of [2, 3]) {
      await approve(page).trigger('click')
      await button(page, 'Gönder').trigger('click')
      expect(api.calls).toHaveLength(calls)
      expect(api.calls.at(-1)).toEqual(approval({ version: 3, confirm_all: false }))
      if (calls === 2) await api.drop()
    }
    await api.answer(approved)
    expect(page.text()).toContain('Bu kampanya onaylandı')
  })
})

describe('onay reddedilince neden yazar, "Yenile" güncel hali getirir', () => {
  test.each(['stale_version', 'already_approved', 'not_ready', 'needs_confirm_all'] as const)('%s', async (code) => {
    const { api, page } = await open(reply())
    await approve(page).trigger('click')
    await button(page, 'Gönder').trigger('click')
    await api.answer(rejected[code])
    const alert = page.get('footer [role=alert]').text()
    expect(alert).toContain(rejected[code].body.error)
    for (const problem of rejected[code].body.problems ?? []) expect(alert).toContain(problem)
    await button(page, 'Yenile').trigger('click')
    expect(api.calls.at(-1)).toEqual({ method: 'GET', path: `/api/campaigns/${saved.id}`, body: undefined })
    await api.answer(reply({ sms_body: 'Diğer sekmenin metni', version: 4 }))
    expect(page.find('footer [role=alert]').exists()).toBe(false)
    await approve(page).trigger('click')
    await button(page, 'Gönder').trigger('click')
    expect(api.calls.at(-1)).toEqual(approval({ version: 4, confirm_all: false }))
  })
})

describe('onay kapalıyken nedeni yazar', () => {
  test('kayıtlı metindeki sorunlar', async () => {
    const { page } = await open(reply({ sms_body: '', problems: ['SMS boş', 'Email metni: bilinmeyen değişken {{kupon}}'] }))
    expect(before(page)).toContain('Onay kapalı')
    expect(before(page)).toContain('SMS boş')
    expect(before(page)).toContain('{{kupon}}')
    expect(before(page)).not.toContain('kontrolden geçti')
    expect(closed(page)).toBe(true)
    expect(page.get('[aria-current]').text()).toBe('Metinler')
  })

  test('kaydedilmemiş metin; eski sorun ve uyarılar kaydedilene kadar görünmez', async () => {
    const { api, page } = await open(reply({ sms_body: '%50 {{kupon}}', problems: ['SMS: bilinmeyen değişken {{kupon}}'], warnings: ["Metindeki %50 indirim brief'te yok"] }))
    await box(page, 'sms_body').setValue('%30 indirim')
    expect(before(page)).toContain('Önce kaydet')
    expect(before(page)).not.toMatch(/kupon|%50|kontrolden geçti/)
    expect(closed(page)).toBe(true)
    await button(page, 'Kaydet').trigger('click')
    await api.answer(reply({ sms_body: '%30 indirim', version: 4 }))
    expect(before(page)).toContain('Metinler kontrolden geçti')
    expect(closed(page)).toBe(false)
  })

  test('üretim sürüyor', async () => {
    const { api, page } = await open(reply())
    await button(card(page, 'Email'), 'Yeniden üret').trigger('click')
    api.stream()
    expect(before(page)).toContain('Email yazılıyor')
    expect(before(page)).not.toContain('kontrolden geçti')
    expect(closed(page)).toBe(true)
  })

  test('seçilen kanallarda kimse yok', async () => {
    const { page } = await open(reply({ send_sms: false, reach: { ...reach, email: 0 } }))
    expect(before(page)).toContain('ulaşılabilen kimse yok')
    expect(closed(page)).toBe(true)
  })

  test('bir kanalda kimse yoksa diğeri yine gider', async () => {
    const { page } = await open(reply({ reach: { ...reach, email: 0 } }))
    expect(closed(page)).toBe(false)
  })

  test('uyarı onayı durdurmaz, ama metin "geçti" sayılmaz', async () => {
    const warning = "Metindeki %50 indirim brief'te yok"
    const { page } = await open(reply({ warnings: [warning] }))
    expect(before(page)).toContain(warning)
    expect(before(page)).not.toMatch(/Onay kapalı|kontrolden geçti/)
    expect(closed(page)).toBe(false)
  })
})

describe('uzunluk sınırı', () => {
  // Kutuda 160, en uzun alıcıda (Mehmet yerine 20 harfli isim) 166 karakter.
  const long = `{{first_name}}${'a'.repeat(146)}`
  const previews = { ...saved.previews!, sms: { example: { first_name: 'Can', city: 'İzmir' }, longest: [{ first_name: 'Muhammed Abdurrahman', city: 'İzmir' }] } }

  test('en uzun alıcıda aşan SMS onayı kapatır, kaydedilmiş olsa da', async () => {
    const { page } = await open(reply({ sms_body: long, previews }))
    expect(before(page)).toContain('Onay kapalı')
    expect(before(page)).toContain('SMS en uzun alıcıda 166 karakter, sınır 160')
    expect(before(page)).not.toContain('kontrolden geçti')
    expect(closed(page)).toBe(true)
  })

  test('tam sınırdaki metin geçer; değişkensiz metinde "en uzun alıcıda" yazmaz', async () => {
    const { page } = await open(reply({ sms_body: 'a'.repeat(160), email_subject: 'b'.repeat(80) }))
    expect(closed(page)).toBe(false)
    await box(page, 'email_subject').setValue('b'.repeat(81))
    expect(before(page)).toContain('Email konusu 81 karakter, sınır 80')
  })

  test('seçilmeyen kanalın uzunluğu onayı durdurmaz', async () => {
    const { page } = await open(reply({ sms_body: long, previews, send_sms: false }))
    expect(before(page)).toContain('Metinler kontrolden geçti')
    expect(closed(page)).toBe(false)
  })
})

describe('kitle herkesi seçiyorsa', () => {
  const confirm = (page: VueWrapper) => channel(page, 'Bütün kullanıcılara')

  test('kutu işaretlenmeden onay kapalıdır, işaretlenince istek confirm_all ile gider', async () => {
    const { api, page } = await open(everyone)
    expect(before(page)).toContain('Kitle bütün kullanıcıları seçiyor')
    expect(before(page)).toContain('5.000 kişi')
    expect(closed(page)).toBe(true)
    await confirm(page).setValue(true)
    expect(before(page)).not.toContain('Onay kapalı')
    await approve(page).trigger('click')
    await button(page, 'Gönder').trigger('click')
    expect(api.calls.at(-1)).toEqual(approval({ version: 3, confirm_all: true }))
  })

  test('yeni brief onu sıfırlar', async () => {
    const { api, page } = await open(everyone)
    await confirm(page).setValue(true)
    await brief(page).setValue('Herkese %40 indirim')
    await page.get('#kitle').trigger('submit')
    await api.answer({ ...everyone, body: { ...everyone.body, brief: 'Herkese %40 indirim', version: 4 } })
    expect(confirm(page).element.checked).toBe(false)
    expect(closed(page)).toBe(true)
  })

  test('"Yenile" de sıfırlar, çünkü brief diğer sekmede değişmiş olabilir', async () => {
    const { api, page } = await open(everyone)
    await confirm(page).setValue(true)
    await approve(page).trigger('click')
    await button(page, 'Gönder').trigger('click')
    await api.answer(rejected.stale_version)
    await button(page, 'Yenile').trigger('click')
    await api.answer({ ...everyone, body: { ...everyone.body, version: 4 } })
    expect(confirm(page).element.checked).toBe(false)
    expect(closed(page)).toBe(true)
  })

  test('kitle herkes değilse kutu çıkmaz', async () => {
    const { page } = await open(reply())
    expect(page.text()).not.toContain('Bütün kullanıcılara')
  })
})

describe('kaydedilmemiş brief', () => {
  test('kural çıkmazsa kutuda kalır ve onay kapalıdır; kayıtlı brief yazılınca onay açılır', async () => {
    const { api, page } = await open(reply())
    expect(page.text()).toContain('SMS ve email metni silinir')
    await brief(page).setValue('VIP müşterilere %30 indirim')
    await page.get('#kitle').trigger('submit')
    await api.answer(rejected.needs_clarification)
    expect(brief(page).element.value).toBe('VIP müşterilere %30 indirim')
    expect(page.get('#kitle').text()).toContain('Kaydedilmedi')
    expect(before(page)).toContain('Brief kaydedilmedi')
    expect(closed(page)).toBe(true)
    await brief(page).setValue(saved.brief)
    expect(before(page)).not.toContain('Onay kapalı')
    expect(closed(page)).toBe(false)
  })

  test('"Yenile" onu ve "Ne değişsin?" isteğini silmez, onay kapalı kalır', async () => {
    const { api, page } = await open(reply())
    const ask = page.get<HTMLInputElement>('[aria-label="SMS: ne değişsin?"]')
    await ask.setValue('kısalt')
    await approve(page).trigger('click')
    await button(page, 'Gönder').trigger('click')
    await api.answer(rejected.stale_version)
    await brief(page).setValue('Ankara dışındakilere %20 indirim')
    await button(page, 'Yenile').trigger('click')
    await api.answer(reply({ sms_body: 'Diğer sekmenin metni', version: 4 }))
    expect(box(page, 'sms_body').element.value).toBe('Diğer sekmenin metni')
    expect(ask.element.value).toBe('kısalt')
    expect(brief(page).element.value).toBe('Ankara dışındakilere %20 indirim')
    expect(page.get('#kitle').text()).toContain('Kaydedilmedi')
    expect(closed(page)).toBe(true)
    await brief(page).setValue(saved.brief)
    expect(closed(page)).toBe(false)
  })
})

test('kayıt geçip üretim başarısız olunca kayıttan dönen sürüm onaylanır', async () => {
  const { api, page } = await open(reply())
  await box(page, 'sms_body').setValue('Elle SMS')
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.answer(reply({ sms_body: 'Elle SMS', sms_source: 'human', version: 4 }))
  await api.stream().push(`event: error\ndata: ${JSON.stringify({ code: 'llm_interrupted', error: 'Metin yarıda kaldı ve kaydedilmedi' })}\n\n`)
  await approve(page).trigger('click')
  await button(page, 'Gönder').trigger('click')
  expect(api.calls.at(-1)).toEqual(approval({ version: 4, confirm_all: false }))
})

test('kanal seçimi kaydedilemezse kutu kayıtlı haline döner, onay o zaman açılır', async () => {
  const { api, page } = await open(reply())
  await channel(page, 'Email').setValue(false)
  expect(closed(page)).toBe(true)
  await api.drop()
  expect(channel(page, 'Email').element.checked).toBe(true)
  await approve(page).trigger('click')
  expect(question(page).text()).toContain('153 email')
})

describe('önizleme', () => {
  test('örnek kişi ile en uzun alıcı arasında geçilir, yazarken değişir', async () => {
    const { page } = await open(reply())
    expect(preview(page).text()).toContain('Merhaba Ayşe, sana özel')
    await button(page, 'En uzun alıcı').trigger('click')
    expect(preview(page).text()).toContain('Merhaba Mehmet, sana özel')
    await box(page, 'sms_body').setValue('Selam {{first_name}}, {{city}} mağazamıza bekleriz')
    expect(preview(page).text()).toContain('Selam Mehmet, İzmir mağazamıza')
    await button(page, 'Örnek kişi').trigger('click')
    expect(preview(page).text()).toContain('Selam Ayşe')
  })

  test('Email kendi alıcılarını gösterir; ismi boş kişide konu büyük harfle başlar', async () => {
    const { page } = await open(reply())
    await button(preview(page), 'Email').trigger('click')
    await button(page, 'En uzun alıcı').trigger('click')
    expect(preview(page).text()).toContain('Değerli müşterimiz, sana özel bir fırsatımız var')
    expect(preview(page).text()).toContain('Merhaba değerli müşterimiz,')
    expect(preview(page).text()).toContain('İsmi kayıtlı değil, İzmir')
  })

  test('metinde değişken yoksa en uzun alıcı seçilemez', async () => {
    const { page } = await open(reply({ sms_body: 'Son gün' }))
    expect(button(page, 'En uzun alıcı').element.disabled).toBe(true)
  })

  test('seçilmeyen kanal gösterilmez', async () => {
    const { page } = await open(reply({ send_sms: false }))
    expect(preview(page).text()).toContain('Ayşe, sana özel bir fırsatımız var')
    expect(preview(page).text()).not.toContain('Merhaba Ayşe, sana özel') // SMS'in cümlesi
    expect(preview(page).findAll('button').map((b) => b.text())).toEqual(['Örnek kişi', 'En uzun alıcı'])
  })

  test('kanalda alıcı yoksa bunu yazar', async () => {
    const { page } = await open(reply({ previews: { ...saved.previews!, sms: { example: null, longest: [] } } }))
    expect(preview(page).text()).toContain('SMS alabilecek kimse yok')
  })
})
