import { enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import { replies } from '../testdata'
import type { CampaignView } from './api'
import { brief, button, channel, open, opened } from './test-helpers'

enableAutoUnmount(afterEach)
beforeEach(() => history.replaceState(null, '', '/'))
afterEach(() => vi.unstubAllGlobals())

const { streams, rejected } = replies
const path = `/api/campaigns/${opened.body.id}/generate`
/** Akan cevabın yarısı: metin görünür ama done gelmemiştir. */
const half = streams.sms.slice(0, streams.sms.indexOf('event: done'))
const failed = (body: object) => `event: error\ndata: ${JSON.stringify(body)}\n\n`
const done = (body: Partial<CampaignView>) => `event: done\ndata: ${JSON.stringify({ ...opened.body, ...body })}\n\n`

const card = (page: VueWrapper, name: 'SMS' | 'Email') => page.get(`[aria-label="${name} metni"]`)
const box = (page: VueWrapper, id: string) => page.get<HTMLTextAreaElement>(`#${id}`).element.value
const withBody = (body: Partial<CampaignView>) => ({ status: 200, body: { ...opened.body, ...body } })

test('metinler sırayla yazılır, email SMS\'ten dönen sürümle başlar', async () => {
  const { api, page } = await open()
  for (const name of ['SMS', 'Email'] as const) expect(card(page, name).text()).not.toMatch(/yazdı|Kaynağı/) // boş metnin kaynağı yok
  void button(page, 'Metinleri üret').trigger('click')
  await button(page, 'Metinleri üret').trigger('click') // çift tıklama
  expect(api.calls.slice(1)).toEqual([{ method: 'POST', path, body: { version: 1, channel: 'sms' } }])

  const sms = api.stream()
  await sms.push(half)
  expect(box(page, 'sms_body')).toContain('Merhaba {{first_name}}')
  expect(page.text()).toContain('SMS yazılıyor…')
  expect(channel(page, 'SMS').element.closest('fieldset')?.disabled).toBe(true)
  await sms.push(streams.sms.slice(half.length))
  expect(card(page, 'SMS').text()).toContain('Mock LLM yazdı')
  expect(api.calls.slice(2)).toEqual([{ method: 'POST', path, body: { version: 2, channel: 'email' } }])
  expect(page.text()).toContain('Email yazılıyor…')

  await api.stream().push(streams.email)
  expect(box(page, 'email_subject')).toBe(replies.ready.body.email_subject)
  expect(box(page, 'email_body')).toBe(replies.ready.body.email_body)
  expect(box(page, 'sms_body')).toBe(replies.ready.body.sms_body)
  expect(card(page, 'Email').text()).toContain('Mock LLM yazdı')
  expect(api.calls).toHaveLength(3)
})

test('metin baştan yazılınca önceki parçalar silinir', async () => {
  const { api, page } = await open()
  await button(page, "SMS'i üret").trigger('click')
  const sms = api.stream()
  const restart = streams.corrected.indexOf('event: restart')
  await sms.push(streams.corrected.slice(0, restart))
  expect(box(page, 'sms_body')).toContain('{{kupon}}')
  await sms.push(streams.corrected.slice(restart, streams.corrected.indexOf('event: done')))
  expect(box(page, 'sms_body')).toBe('Selam {{first_name}}, %30 indirim')
})

test('yarıda kalan metin silinir, önceki geri gelir ve kaydedilmediği yazar', async () => {
  const { api, page } = await open(replies.ready)
  await button(page, 'Yeniden üret').trigger('click')
  const sms = api.stream()
  await sms.push(streams.cut.slice(0, streams.cut.indexOf('event: error')))
  expect(box(page, 'sms_body')).toBe('Selam {{first_name}}, %30 indirim')
  await sms.push(streams.cut.slice(streams.cut.indexOf('event: error')))
  expect(box(page, 'sms_body')).toBe(replies.ready.body.sms_body)
  expect(card(page, 'SMS').get('[role=alert]').text()).toContain('kaydedilmedi')
  expect(button(card(page, 'SMS'), 'Yeniden üret').element.disabled).toBe(false)
  expect(card(page, 'Email').find('[role=alert]').exists()).toBe(false)
  expect(api.calls).toHaveLength(2) // yalnızca SMS istendi, email'e dokunulmadı
})

test('SMS kontrolden geçmezse nedeni yanında yazar, email yine denenir', async () => {
  const { api, page } = await open()
  await button(page, 'Metinleri üret').trigger('click')
  await api.stream().push(streams.invalid)
  expect(card(page, 'SMS').get('[role=alert]').text()).toContain('bilinmeyen değişken {{kupon}}')
  expect(box(page, 'sms_body')).toBe('')
  expect(api.calls.at(-1)?.body).toEqual({ version: 1, channel: 'email' }) // SMS kaydedilmedi, sürüm aynı
  await api.stream().push(done({ email_subject: 'Konu', email_body: 'Metin', version: 2 }))
  expect(card(page, 'Email').find('[role=alert]').exists()).toBe(false)
  expect(card(page, 'SMS').find('[role=alert]').exists()).toBe(true) // hata kaybolmaz
  await button(card(page, 'SMS'), "SMS'i üret").trigger('click')
  expect(card(page, 'SMS').find('[role=alert]').exists()).toBe(false) // yeniden denerken eskisi kalkar
})

test.each(['llm_refused', 'llm_cut_off', 'llm_interrupted'])('SMS %s ile biterse email yine denenir', async (code) => {
  const { api, page } = await open()
  await button(page, 'Metinleri üret').trigger('click')
  await api.stream().push(failed({ code, error: 'SMS yazılamadı' }))
  expect(card(page, 'SMS').get('[role=alert]').text()).toBe('SMS yazılamadı')
  expect(api.calls.at(-1)?.body).toEqual({ version: 1, channel: 'email' })
})

describe('email de aynı hatayı alacaksa istenmez', () => {
  test.each(['llm_unauthorized', 'llm_unavailable'] as const)('%s', async (code) => {
    const { api, page } = await open()
    await button(page, 'Metinleri üret').trigger('click')
    await api.stream().push(failed(rejected[code].body))
    expect(card(page, 'SMS').get('[role=alert]').text()).toBe(rejected[code].body.error)
    expect(api.calls).toHaveLength(2)
    expect(button(page, 'Metinleri üret').element.disabled).toBe(false)
  })

  test.each(['stale_version', 'generating', 'already_approved'] as const)('%s', async (code) => {
    const { api, page } = await open()
    await button(page, 'Metinleri üret').trigger('click')
    await api.answer(rejected[code])
    expect(card(page, 'SMS').get('[role=alert]').text()).toContain(rejected[code].body.error)
    expect(api.calls).toHaveLength(2)
  })

  test('sunucu hatası', async () => {
    const { api, page } = await open()
    await button(page, 'Metinleri üret').trigger('click')
    await api.stream().push(failed({ code: 'internal', error: 'Beklenmeyen bir hata oldu, tekrar deneyin' }))
    expect(card(page, 'SMS').get('[role=alert]').text()).toContain('Beklenmeyen bir hata')
    expect(api.calls).toHaveLength(2)
  })

  test('sunucuya ulaşılamıyor', async () => {
    const { api, page } = await open()
    await button(page, 'Metinleri üret').trigger('click')
    await api.drop()
    expect(card(page, 'SMS').get('[role=alert]').text()).toContain('Sunucuya ulaşılamadı')
    expect(api.calls).toHaveLength(2)
  })
})

test.each(['drop', 'close'] as const)('bağlantı üretim ortasında koparsa (%s) "Yenile" kayıtlı metni getirir', async (end) => {
  const { api, page } = await open()
  await button(page, 'Metinleri üret').trigger('click')
  const sms = api.stream()
  await sms.push(half)
  await sms[end]()
  expect(box(page, 'sms_body')).toBe('')
  expect(card(page, 'SMS').get('[role=alert]').text()).toContain('Bağlantı koptu')
  expect(api.calls).toHaveLength(2)
  await button(page, 'Yenile').trigger('click')
  await api.answer(replies.ready) // metin aslında kaydedilmiş
  expect(box(page, 'sms_body')).toBe(replies.ready.body.sms_body)
  expect(page.find('[role=alert]').exists()).toBe(false)
})

test('sayfa yeniden açılınca SMS durur, üretim kendiliğinden başlamaz, boş email için düğme çıkar', async () => {
  const { sms_body, sms_source } = replies.ready.body
  const { api, page } = await open(withBody({ sms_body, sms_source, version: 2 }))
  expect(api.calls).toHaveLength(1)
  expect(box(page, 'sms_body')).toBe(sms_body)
  expect(card(page, 'SMS').text()).toContain('Mock LLM yazdı')
  expect(card(page, 'Email').text()).not.toMatch(/yazdı|Kaynağı/)
  await button(card(page, 'Email'), "Email'i üret").trigger('click')
  expect(api.calls.at(-1)?.body).toEqual({ version: 2, channel: 'email' })
})

test('yalnızca seçilen kanalın metni üretilir', async () => {
  const { page } = await open(withBody({ send_email: false }))
  expect(page.find('[aria-label="Email metni"]').exists()).toBe(false)
  expect(page.text()).not.toContain('Metinleri üret')
  expect(button(page, "SMS'i üret").element.disabled).toBe(false)
  const { page: none } = await open(withBody({ send_sms: false, send_email: false }))
  expect(none.text()).toContain('en az bir kanal seç')
})

test('kaydedilmemiş brief varken üretim düğmeleri kapalıdır', async () => {
  const { page } = await open()
  const buttons = () => [button(page, 'Metinleri üret'), button(page, "SMS'i üret"), button(page, "Email'i üret")].map((b) => b.element.disabled)
  expect(buttons()).toEqual([false, false, false])
  await brief(page).setValue('Ankara dışındakilere %20 indirim')
  expect(buttons()).toEqual([true, true, true])
  expect(page.text()).toContain('önce kitleyi yeniden çıkar')
  await brief(page).setValue(opened.body.brief)
  expect(buttons()).toEqual([false, false, false])
})

test('yeni brief kaydedilince eski metinler ve hataları gider', async () => {
  const { api, page } = await open(replies.ready)
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.stream().push(streams.invalid)
  await brief(page).setValue('Ankara dışındakilere %20 indirim')
  await page.get('form').trigger('submit')
  await api.answer({ status: 200, body: { ...replies.created.body, id: replies.ready.body.id, version: 4, brief: 'Ankara dışındakilere %20 indirim' } })
  expect(box(page, 'sms_body') + box(page, 'email_body')).toBe('')
  expect(page.find('[role=alert]').exists()).toBe(false)
})

test('sayaç en uzun alıcıyı sayar; değişken yoksa yalnızca sayı yazar', async () => {
  const long = { first_name: 'Muhammed Abdurrahman', city: 'Van' }
  const { page } = await open(
    withBody({
      sms_body: 'Merhaba {{first_name}}',
      email_subject: '%30 indirim 🎉',
      previews: { sms: { example: long, longest: [long] }, email: { example: long, longest: [long] } },
    }),
  )
  expect(card(page, 'SMS').text()).toContain('28 / 160 · en uzun alıcıda')
  expect(card(page, 'Email').text()).toContain('13 / 80')
  expect(card(page, 'Email').text()).not.toContain('en uzun alıcıda')
})
