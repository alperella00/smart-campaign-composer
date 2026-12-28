import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { replies, type Reply } from '../testdata'
import type { CampaignView } from './api'
import App from './App.vue'

enableAutoUnmount(afterEach)
beforeEach(() => history.replaceState(null, '', '/'))
afterEach(() => vi.unstubAllGlobals())

const { created, rejected } = replies
const draft = created.body
/** created'ın GET ile okunan hali. */
const opened: Reply<CampaignView> = { status: 200, body: { ...replies.ready.body, ...draft } }

/** Ağın yerine geçer: istekler calls'ta birikir, cevabı test answer ile verir. */
function server() {
  const calls: { method: string; path: string; body: unknown }[] = []
  const waiting: { resolve: (r: Response) => void; reject: (e: Error) => void }[] = []
  vi.stubGlobal('fetch', (path: string, init: RequestInit) => {
    calls.push({ method: init.method ?? '', path, body: init.body ? JSON.parse(init.body as string) : undefined })
    return new Promise<Response>((resolve, reject) => waiting.push({ resolve, reject }))
  })
  const next = () => {
    const request = waiting.shift()
    if (!request) throw new Error('cevap bekleyen istek yok')
    return request
  }
  return {
    calls,
    async answer(reply: Reply<unknown>) {
      next().resolve(new Response(JSON.stringify(reply.body), { status: reply.status }))
      await flushPromises()
    },
    async drop() {
      next().reject(new TypeError('Failed to fetch'))
      await flushPromises()
    },
  }
}

const brief = (page: VueWrapper) => page.get<HTMLTextAreaElement>('#brief')

function button(page: VueWrapper, text: string) {
  const found = page.findAll('button').find((b) => b.text() === text)
  if (!found) throw new Error(`"${text}" düğmesi yok: ${page.text()}`)
  return found
}

function channel(page: VueWrapper, name: string) {
  const label = page.findAll('label').find((l) => l.text().startsWith(name))
  if (!label) throw new Error(`${name} kutusu yok`)
  return label.get<HTMLInputElement>('input')
}

/** Kayıtlı taslağı adresindeki numarayla açar. */
async function open(reply: Reply<CampaignView> = opened) {
  history.replaceState(null, '', `/?campaign=${reply.body.id}`)
  const api = server()
  const page = mount(App)
  await api.answer(reply)
  return { api, page }
}

test('ilk brief kitleyi getirir, çift tıklamada tek istek gider', async () => {
  const api = server()
  const page = mount(App)
  expect(button(page, 'Kitleyi çıkar').element.disabled).toBe(true) // kutu boş
  await brief(page).setValue(draft.brief)
  const form = page.get('form')
  void form.trigger('submit')
  await form.trigger('submit')
  expect(button(page, 'Kitle çıkarılıyor…').element.disabled).toBe(true)
  expect(api.calls).toEqual([{ method: 'POST', path: '/api/campaigns', body: { brief: draft.brief } }])

  await api.answer({ status: 201, body: { ...draft, reach: { matched: 200, sms: 135, email: 153, total: 5000, everyone: false } } })
  expect(page.text()).toContain('200 / 5.000 kişi')
  expect(page.text()).toContain('SMS 135 kişi')
  expect(page.text()).toContain('Email 153 kişi')
  expect(page.text()).toContain('İzmir')
  expect(location.search).toBe(`?campaign=${draft.id}`)
})

test('adresteki kampanya açılır; kaynağı ve mock uyarısı kuralın üstünde yazar', async () => {
  const { api, page } = await open()
  expect(api.calls).toEqual([{ method: 'GET', path: `/api/campaigns/${draft.id}`, body: undefined }])
  expect(brief(page).element.value).toBe(draft.brief)
  const text = page.text()
  expect(text).toContain('Mock LLM çıkardı')
  expect(draft.notice).not.toBe('')
  expect(text.indexOf(draft.notice)).toBeGreaterThan(-1)
  expect(text.indexOf(draft.notice)).toBeLessThan(text.indexOf('Şehir'))
})

test('olmayan kampanyada brief kutusu değil hata çıkar', async () => {
  history.replaceState(null, '', '/?campaign=999')
  const api = server()
  const page = mount(App)
  expect(page.text()).toContain('Kampanya açılıyor…')
  await api.answer(rejected.not_found)
  expect(page.text()).toContain(rejected.not_found.body.error)
  expect(page.find('#brief').exists()).toBe(false)
})

test('açılırken sunucuya ulaşılamazsa tekrar denenebilir', async () => {
  history.replaceState(null, '', `/?campaign=${draft.id}`)
  const api = server()
  const page = mount(App)
  await api.drop()
  expect(page.text()).toContain('Sunucuya ulaşılamadı')
  await button(page, 'Tekrar dene').trigger('click')
  await api.answer(opened)
  expect(brief(page).element.value).toBe(draft.brief)
})

test("Claude'un sorusu brief kutusunun altında çıkar, yazılan brief kutuda kalır", async () => {
  const api = server()
  const page = mount(App)
  await brief(page).setValue('VIP müşterilere %30 indirim')
  await page.get('form').trigger('submit')
  await api.answer(rejected.needs_clarification)
  expect(page.get('form [role=alert]').text()).toBe(rejected.needs_clarification.body.error)
  expect(brief(page).element.value).toBe('VIP müşterilere %30 indirim')
  expect(button(page, 'Kitleyi çıkar').element.disabled).toBe(false)
  expect(location.search).toBe('') // kampanya açılmadı
})

test('yeni brief kabul edilmezse kayıtlı kitle kalır, kutuda "Kaydedilmedi" yazar', async () => {
  const { api, page } = await open()
  expect(page.text()).not.toContain('Kaydedilmedi')
  expect(button(page, 'Kitleyi yeniden çıkar').element.disabled).toBe(true) // değişen bir şey yok
  await brief(page).setValue('VIP müşterilere %30 indirim')
  expect(page.text()).toContain('Kaydedilmedi')
  await page.get('form').trigger('submit')
  expect(api.calls.at(-1)).toEqual({
    method: 'PUT',
    path: `/api/campaigns/${draft.id}/brief`,
    body: { version: draft.version, brief: 'VIP müşterilere %30 indirim' },
  })
  await api.answer(rejected.needs_clarification)
  expect(brief(page).element.value).toBe('VIP müşterilere %30 indirim')
  expect(page.text()).toContain('Kaydedilmedi')
  expect(page.text()).toContain('İzmir')
})

test('metin varken briefin metinleri sileceği önceden yazar', async () => {
  const warning = 'SMS ve email metni silinir'
  expect((await open()).page.text()).not.toContain(warning)
  expect((await open(replies.ready)).page.text()).toContain(warning)
})

test('kanal kutusu gördüğü sürümle kaydedilir', async () => {
  const { api, page } = await open()
  await channel(page, 'SMS').setValue(false)
  expect(api.calls.at(-1)).toEqual({ method: 'PATCH', path: `/api/campaigns/${draft.id}`, body: { version: draft.version, send_sms: false } })
  await api.answer({ status: 200, body: { ...draft, send_sms: false, version: draft.version + 1 } })
  expect(channel(page, 'SMS').element.checked).toBe(false)
  await channel(page, 'Email').setValue(false)
  expect(api.calls.at(-1)?.body).toEqual({ version: draft.version + 1, send_email: false })
})

test('kanal kaydı başarısız olursa kutu kayıtlı haline döner', async () => {
  const { api, page } = await open()
  await channel(page, 'SMS').setValue(false)
  expect(channel(page, 'SMS').element.checked).toBe(false)
  await api.drop()
  expect(channel(page, 'SMS').element.checked).toBe(true)
  expect(page.get('[role=alert]').text()).toContain('Sunucuya ulaşılamadı')
})

test('sürüm eskiyse "Yenile" güncel kampanyayı getirir, yazılan brief silinmez', async () => {
  const { api, page } = await open()
  await brief(page).setValue('Ankara dışındakilere %20 indirim')
  await page.get('form').trigger('submit')
  await api.answer(rejected.stale_version)
  expect(page.get('[role=alert]').text()).toContain(rejected.stale_version.body.error)

  await button(page, 'Yenile').trigger('click')
  await api.drop() // "Yenile" de başarısız olabilir, nedeni görünmeli
  expect(page.get('[role=alert]').text()).toContain('Sunucuya ulaşılamadı')

  await page.get('form').trigger('submit')
  await api.answer(rejected.stale_version)
  await button(page, 'Yenile').trigger('click')
  await api.answer({ status: 200, body: { ...opened.body, version: 7, send_email: false, brief: 'Diğer sekmenin briefi' } })
  expect(page.find('[role=alert]').exists()).toBe(false)
  expect(channel(page, 'Email').element.checked).toBe(false)
  expect(brief(page).element.value).toBe('Ankara dışındakilere %20 indirim')
  expect(page.text()).toContain('Kaydedilmedi')

  await page.get('form').trigger('submit')
  expect(api.calls.at(-1)?.body).toEqual({ version: 7, brief: 'Ankara dışındakilere %20 indirim' })
})

test('onaylanmış kampanyada brief ve kanal değiştirilemez', async () => {
  for (const reply of [replies.sending, replies.completed]) {
    const { page } = await open(reply)
    expect(page.text()).toContain('onaylandı')
    expect(page.find('textarea, input').exists()).toBe(false)
  }
})
