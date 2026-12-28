import { enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { replies } from '../testdata'
import type { CampaignView } from './api'
import { box, brief, button, card, open } from './test-helpers'

enableAutoUnmount(afterEach)
beforeEach(() => history.replaceState(null, '', '/'))
afterEach(() => vi.unstubAllGlobals())

const { ready, rejected } = replies
const saved = ready.body
const path = `/api/campaigns/${saved.id}`
const reply = (body: Partial<CampaignView>) => ({ status: 200, body: { ...saved, ...body } })
const done = (body: Partial<CampaignView>) => `event: done\ndata: ${JSON.stringify({ ...saved, ...body })}\n\n`
const failed = `event: error\ndata: ${JSON.stringify({ code: 'llm_interrupted', error: 'Metin yarıda kaldı ve kaydedilmedi' })}\n\n`
const patch = (body: object) => ({ method: 'PATCH', path, body })
const generate = (body: object) => ({ method: 'POST', path: `${path}/generate`, body })

const ask = (page: VueWrapper, name: 'SMS' | 'Email') => page.get<HTMLInputElement>(`[aria-label="${name}: ne değişsin?"]`)
const save = (page: VueWrapper) => button(page, 'Kaydet')

test('yazarken sayaç değişir, "Kaydet" yalnızca değişen alanı görülen sürümle gönderir', async () => {
  const { api, page } = await open(ready)
  expect(save(page).element.disabled).toBe(true)
  await box(page, 'sms_body').setValue('Son gün 🎉')
  expect(card(page, 'SMS').text()).toContain('9 / 160')
  expect(card(page, 'SMS').text()).toContain('Kaydedilmedi')
  expect(card(page, 'Email').text()).not.toContain('Kaydedilmedi')
  await save(page).trigger('click')
  expect(api.calls.slice(1)).toEqual([patch({ version: 3, sms_body: 'Son gün 🎉' })])
  await api.answer(reply({ sms_body: 'Son gün 🎉', sms_source: 'human', version: 4 }))
  expect(card(page, 'SMS').text()).toContain('Elle düzenlendi')
  expect(page.text()).not.toContain('Kaydedilmedi')
  expect(save(page).element.disabled).toBe(true)
})

test('kayıtlı metne geri dönülünce kaydedilecek bir şey kalmaz', async () => {
  const { page } = await open(ready)
  await box(page, 'email_subject').setValue('Başka konu')
  expect(save(page).element.disabled).toBe(false)
  await box(page, 'email_subject').setValue(saved.email_subject)
  expect(save(page).element.disabled).toBe(true)
  expect(page.text()).not.toContain('Kaydedilmedi')
})

test('kayıt başarısız olursa yazılan kutuda kalır ve yeniden kaydedilebilir', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Elle')
  await save(page).trigger('click')
  await api.drop()
  expect(page.get('[role=alert]').text()).toContain('Sunucuya ulaşılamadı')
  expect(box(page, 'sms_body').element.value).toBe('Elle')
  await save(page).trigger('click')
  expect(api.calls.at(-1)).toEqual(patch({ version: 3, sms_body: 'Elle' }))
})

test('kayıt sürerken yazılan metin kaybolmaz', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Elle')
  await save(page).trigger('click')
  await box(page, 'sms_body').setValue('Elle, devamı')
  await api.answer(reply({ sms_body: 'Elle', sms_source: 'human', version: 4 }))
  expect(box(page, 'sms_body').element.value).toBe('Elle, devamı')
  await save(page).trigger('click')
  expect(api.calls.at(-1)).toEqual(patch({ version: 4, sms_body: 'Elle, devamı' }))
})

test('üretimden önce iki kanalın metni tek istekle kaydedilir, üretim dönen sürümle başlar', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Elle SMS')
  await box(page, 'email_body').setValue('Elle email')
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  expect(api.calls.slice(1)).toEqual([patch({ version: 3, sms_body: 'Elle SMS', email_body: 'Elle email' })])
  await api.answer(reply({ sms_body: 'Elle SMS', email_body: 'Elle email', version: 4 }))
  expect(api.calls.slice(2)).toEqual([generate({ version: 4, channel: 'sms' })])
  await api.stream().push(done({ sms_body: 'Yeni SMS', email_body: 'Elle email', version: 5 }))
  expect(box(page, 'sms_body').element.value).toBe('Yeni SMS')
  expect(card(page, 'SMS').text()).toContain('Elle SMS') // yazılan altta duruyor
  expect(box(page, 'email_body').element.value).toBe('Elle email')
})

test('üretimden önceki kayıt reddedilirse üretim istenmez, metinler kutuda kalır', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Elle SMS')
  await box(page, 'email_body').setValue('Elle email')
  await button(card(page, 'Email'), 'Yeniden üret').trigger('click')
  await api.answer(rejected.stale_version)
  expect(api.calls).toHaveLength(2)
  expect(card(page, 'Email').get('[role=alert]').text()).toContain(rejected.stale_version.body.error)
  expect(box(page, 'sms_body').element.value).toBe('Elle SMS')
  expect(box(page, 'email_body').element.value).toBe('Elle email')
})

test('kayıt geçip üretim başarısız olunca düzenleme kayıtlı kalır, sonraki üretim yeni sürümle gider', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Elle SMS')
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.answer(reply({ sms_body: 'Elle SMS', sms_source: 'human', version: 4 }))
  await api.stream().push(failed)
  expect(box(page, 'sms_body').element.value).toBe('Elle SMS')
  expect(card(page, 'SMS').text()).toContain('Elle düzenlendi')
  expect(card(page, 'SMS').text()).not.toContain('Eskiye dön') // kutudan bir şey çıkmadı
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  expect(api.calls.slice(3)).toEqual([generate({ version: 4, channel: 'sms' })])
})

test('"Ne değişsin?" isteği gider; eski metin altta durur ve "Eskiye dön" onu geri getirip kaydeder', async () => {
  const { api, page } = await open(ready)
  await ask(page, 'Email').setValue('daha samimi olsun')
  await card(page, 'Email').get('form').trigger('submit')
  expect(api.calls.slice(1)).toEqual([generate({ version: 3, channel: 'email', request: 'daha samimi olsun' })])
  await api.stream().push(done({ email_subject: 'Yeni konu', email_body: 'Yeni metin', version: 4 }))
  expect(ask(page, 'Email').element.value).toBe('')
  expect(card(page, 'Email').text()).toContain(saved.email_subject)

  await button(page, 'Eskiye dön').trigger('click')
  expect(box(page, 'email_subject').element.value).toBe(saved.email_subject)
  expect(box(page, 'email_body').element.value).toBe(saved.email_body)
  expect(api.calls.at(-1)).toEqual(patch({ version: 4, email_subject: saved.email_subject, email_body: saved.email_body }))
  await api.answer(reply({ email_source: 'human', version: 5 }))
  expect(card(page, 'Email').text()).toContain('Yeni metin') // bu kez yenisi altta
  await button(page, 'Eskiye dön').trigger('click')
  expect(api.calls.at(-1)).toEqual(patch({ version: 5, email_subject: 'Yeni konu', email_body: 'Yeni metin' }))
})

test('"Ne değişsin?" başarısız olursa istek kutusunda kalır, metin değişmez', async () => {
  const { api, page } = await open(ready)
  await ask(page, 'SMS').setValue('kısalt')
  await card(page, 'SMS').get('form').trigger('submit')
  await api.stream().push(failed)
  expect(ask(page, 'SMS').element.value).toBe('kısalt')
  expect(box(page, 'sms_body').element.value).toBe(saved.sms_body)
  expect(box(page, 'sms_body').element.readOnly).toBe(false) // elle de yazılabilir
})

test('metin yokken veya istek boşken "Değiştir" kapalıdır', async () => {
  const { page } = await open(reply({ sms_body: '', sms_source: '' }))
  expect(ask(page, 'SMS').element.disabled).toBe(true)
  expect(button(card(page, 'Email'), 'Değiştir').element.disabled).toBe(true)
  await ask(page, 'Email').setValue('  ')
  expect(button(card(page, 'Email'), 'Değiştir').element.disabled).toBe(true)
  await ask(page, 'Email').setValue('kısalt')
  expect(button(card(page, 'Email'), 'Değiştir').element.disabled).toBe(false)
  await box(page, 'sms_body').setValue('Elle') // elle yazılan metin de değiştirilebilir
  expect(ask(page, 'SMS').element.disabled).toBe(false)
  await box(page, 'email_subject').setValue('')
  await box(page, 'email_body').setValue('') // istek yazılmışken metin silinirse
  expect(button(card(page, 'Email'), 'Değiştir').element.disabled).toBe(true)
})

test('"Yenile"de güncel metin gelir, kaydedilmemiş olan altta durur; "Benimkini kullan" onu kaydeder', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Benim metnim')
  await ask(page, 'SMS').setValue('kısalt')
  await save(page).trigger('click')
  await api.answer(rejected.stale_version)
  await button(page, 'Yenile').trigger('click')
  await api.answer(reply({ sms_body: 'Diğer sekmenin metni', version: 7 }))
  expect(box(page, 'sms_body').element.value).toBe('Diğer sekmenin metni')
  expect(card(page, 'SMS').text()).toContain('Benim metnim')
  expect(ask(page, 'SMS').element.value).toBe('kısalt')
  expect(card(page, 'Email').text()).not.toContain('Benimkini kullan')
  expect(api.calls).toHaveLength(3) // sessizce hiçbir şey kaydedilmedi

  await button(page, 'Benimkini kullan').trigger('click')
  expect(api.calls.at(-1)).toEqual(patch({ version: 7, sms_body: 'Benim metnim' }))
  await api.answer(reply({ sms_body: 'Benim metnim', sms_source: 'human', version: 8 }))
  expect(card(page, 'SMS').text()).toContain('Diğer sekmenin metni')
  expect(button(page, 'Eskiye dön').element.disabled).toBe(false)
})

test('"Yenile" aynı metni getirirse altta bir şey çıkmaz', async () => {
  const { api, page } = await open(ready)
  await box(page, 'sms_body').setValue('Aynı metin')
  await save(page).trigger('click')
  await api.answer(rejected.stale_version)
  await button(page, 'Yenile').trigger('click')
  await api.answer(reply({ sms_body: 'Aynı metin', version: 4 }))
  expect(page.text()).not.toMatch(/Benimkini kullan|Eskiye dön|Kaydedilmedi/)
})

test('üretim ortasında bağlantı kopup metin kaydedilmişse "Yenile"den sonra eski metin altta durur', async () => {
  const { api, page } = await open(ready)
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.stream().close()
  await button(page, 'Yenile').trigger('click')
  await api.answer(reply({ sms_body: 'Yeni SMS', version: 4 }))
  expect(box(page, 'sms_body').element.value).toBe('Yeni SMS')
  expect(card(page, 'SMS').text()).toContain(saved.sms_body)
  expect(button(page, 'Eskiye dön').element.disabled).toBe(false)
})

test("email üretilirken SMS'e yazılan kaybolmaz, bitince yeni sürümle kaydedilir", async () => {
  const { api, page } = await open(ready)
  await button(card(page, 'Email'), 'Yeniden üret').trigger('click')
  const email = api.stream()
  expect(box(page, 'email_body').element.readOnly).toBe(true)
  await box(page, 'sms_body').setValue('Bu arada yazdım')
  expect(save(page).element.disabled).toBe(true) // üretim sürerken backend de reddederdi
  await email.push(done({ email_body: 'Yeni metin', version: 4 }))
  expect(box(page, 'sms_body').element.value).toBe('Bu arada yazdım')
  await save(page).trigger('click')
  expect(api.calls.at(-1)).toEqual(patch({ version: 4, sms_body: 'Bu arada yazdım' }))
})

test('"Eskiye dön" kaydedilemezse iki metin de durur', async () => {
  const { api, page } = await open(ready)
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.stream().push(done({ sms_body: 'Yeni SMS', version: 4 }))
  await button(page, 'Eskiye dön').trigger('click')
  await api.drop()
  expect(box(page, 'sms_body').element.value).toBe(saved.sms_body)
  expect(card(page, 'SMS').text()).toContain('Kaydedilmedi')
  expect(card(page, 'SMS').text()).toContain('Yeni SMS')
})

test('yeni brief beklenirken metne yazılamaz, gelince kutular ve alttakiler boşalır', async () => {
  const { api, page } = await open(ready)
  await button(card(page, 'SMS'), 'Yeniden üret').trigger('click')
  await api.stream().push(done({ sms_body: 'Yeni SMS', version: 4 }))
  await brief(page).setValue('Ankara dışındakilere %20 indirim')
  await page.get('#kitle').trigger('submit')
  expect(box(page, 'sms_body').element.readOnly).toBe(true)
  await api.answer({ status: 200, body: { ...replies.created.body, id: saved.id, version: 5, brief: 'Ankara dışındakilere %20 indirim' } })
  expect(box(page, 'sms_body').element.value + box(page, 'email_body').element.value).toBe('')
  expect(page.text()).not.toMatch(/Eskiye dön|Kaydedilmedi/)
})

test('kaydedilmemiş metin de silinecekse brief bunu önceden yazar', async () => {
  const { page } = await open(reply({ sms_body: '', email_subject: '', email_body: '' }))
  expect(page.text()).not.toContain('metni silinir')
  await box(page, 'sms_body').setValue('Elle')
  expect(page.text()).toContain('metni silinir')
})
