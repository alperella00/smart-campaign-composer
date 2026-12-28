import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import { replies } from '../testdata'
import type { CampaignView, MessageStatus } from './api'
import { button, open } from './test-helpers'

enableAutoUnmount(afterEach)
beforeEach(() => {
  history.replaceState(null, '', '/')
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const saved = replies.sending.body
const none: Record<MessageStatus, number> = { sent: 0, queued: 0, sending: 0, retry_wait: 0, failed: 0, unknown: 0, skipped: 0 }
const view = (sms: Partial<typeof none>, body: Partial<CampaignView> = {}) => ({
  status: 200,
  body: { ...saved, messages: { sms: { ...none, ...sms }, email: { ...none, sent: 153 } }, ...body },
})
const completed = { status: 'completed' } as const

const panel = (page: VueWrapper, name = 'SMS') => page.get(`[aria-label="${name} gönderimi"]`).text()
/** Ekrandaki durum satırları. */
const rows = (page: VueWrapper) =>
  Object.fromEntries(page.get('[aria-label="SMS gönderimi"]').findAll('dl > div').map((row) => [row.get('dt').text(), row.get('dd').text()]))
const wait = async (ms: number) => {
  vi.advanceTimersByTime(ms)
  await flushPromises()
}

test('her durum ayrı yazar, toplamları kampanyanın mesaj sayısıdır', async () => {
  const { page } = await open(view({ sent: 1100, queued: 20, sending: 3, retry_wait: 4, failed: 5, unknown: 6, skipped: 7 }))
  expect(rows(page)).toEqual({
    Gönderildi: '1.100',
    Sırada: '20',
    Gönderiliyor: '3',
    'Tekrar denenecek': '4',
    Başarısız: '5',
    'Sonucu bilinmiyor': '6',
    'Atlandı, izin geri çekilmiş': '7',
  })
  expect(panel(page)).toContain('1.100 / 1.145 gönderildi')
  const bar = page.get<HTMLProgressElement>('progress').element
  expect([bar.value, bar.max]).toEqual([1118, 1145]) // bekleyen 27 dışında hepsi bitti
})

describe('sayıların yenilenmesi', () => {
  test('cevaptan 1 saniye sonra yeniden sorulur, kampanya bitince durur', async () => {
    const { api, page } = await open(view({ queued: 135 }))
    expect(page.get('#sending').text()).toBe('Gönderiliyor')
    expect(api.calls).toHaveLength(2)
    await wait(5000)
    expect(api.calls).toHaveLength(2) // cevap gelmeden yenisi gitmez
    await api.answer(view({ sent: 60, queued: 75 }))
    expect(panel(page)).toContain('60 / 135 gönderildi')
    await wait(999)
    expect(api.calls).toHaveLength(2)
    await wait(1)
    expect(api.calls.slice(1)).toEqual(Array(2).fill({ method: 'GET', path: `/api/campaigns/${saved.id}`, body: undefined }))
    await api.answer(view({ sent: 135 }, completed))
    expect(page.get('#sending').text()).toBe('Tamamlandı')
    await wait(10_000)
    expect(api.calls).toHaveLength(3)
  })

  test('biten kampanya açılınca bir daha sorulmaz', async () => {
    const { api, page } = await open(view({ sent: 135 }, completed))
    await wait(10_000)
    expect(api.calls).toHaveLength(1)
    expect(panel(page)).toContain('135 / 135 gönderildi')
  })

  test.each(['istek yoldayken', 'sıradaki istek beklerken'])('ekran %s kapanırsa durur', async (when) => {
    const { api, page } = await open(view({ queued: 135 }))
    if (when === 'istek yoldayken') page.unmount()
    await api.answer(view({ queued: 100, sent: 35 }))
    if (when !== 'istek yoldayken') page.unmount()
    await wait(10_000)
    expect(api.calls).toHaveLength(2)
  })
})

describe('bağlantı kopunca', () => {
  test.each([
    ['sunucuya ulaşılamıyor', (api: Awaited<ReturnType<typeof open>>['api']) => api.drop()],
    ['sunucu hata veriyor', (api: Awaited<ReturnType<typeof open>>['api']) => api.answer({ status: 500, body: { code: 'internal', error: 'Beklenmeyen bir hata oldu' } })],
  ])('%s: son sayılar kalır, sonraki başarılı cevapta yazı kalkar', async (_, fail) => {
    const { api, page } = await open(view({ sent: 60, queued: 75 }))
    await fail(api)
    expect(page.get('[role=alert]').text()).toContain('Bağlantı koptu, son bilinen sayılar')
    expect(panel(page)).toContain('60 / 135 gönderildi')
    expect(page.get('#sending').text()).toBe('Gönderiliyor')
    await wait(1000)
    await api.answer(view({ sent: 135 }, completed))
    expect(page.find('[role=alert]').exists()).toBe(false)
    expect(panel(page)).toContain('135 / 135 gönderildi')
  })

  test('5 saniye cevap vermeyen sunucu da kopmuş sayılır', async () => {
    const limit = new AbortController()
    const timeout = vi.spyOn(AbortSignal, 'timeout').mockReturnValue(limit.signal)
    const { page } = await open(view({ sent: 60, queued: 75 }))
    expect(timeout).toHaveBeenCalledWith(5000)
    expect(page.find('[role=alert]').exists()).toBe(false)
    limit.abort()
    await flushPromises()
    expect(page.get('[role=alert]').text()).toContain('Bağlantı koptu')
    expect(panel(page)).toContain('60 / 135 gönderildi')
  })
})

test('onaydan hemen sonra taslağın 0 sayıları görünmez, ilk istek beklemeden gider', async () => {
  const { api, page } = await open(replies.ready)
  await button(page, 'Onayla ve gönder').trigger('click')
  await button(page, 'Gönder').trigger('click')
  await api.answer(replies.approved)
  expect(api.calls.at(-1)?.method).toBe('GET')
  expect(page.text()).toContain('Sayılar geliyor…')
  expect(page.find('progress').exists()).toBe(false)
  await api.drop()
  expect(page.get('[role=alert]').text()).toContain('sayılar henüz alınamadı')
  expect(page.find('progress').exists()).toBe(false)
  await wait(1000)
  await api.answer(replies.sending)
  expect(panel(page)).toContain('0 / 2 gönderildi')
})

test('"Sonucu bilinmiyor ne demek?" yalnızca böyle bir mesaj varsa çıkar', async () => {
  const { api, page } = await open(view({ queued: 1, failed: 5 }))
  expect(page.text()).not.toContain('ne demek?')
  await api.answer(view({ failed: 5, unknown: 1 }, completed))
  expect(page.text()).toContain('Sonucu bilinmiyor ne demek?')
})

describe('duran kanal', () => {
  test("nedeni ve ne zaman süreceği yalnızca o kanalda yazar", async () => {
    const { api, page } = await open(replies.paused)
    expect(panel(page)).toContain('SMS gönderimi durdu')
    expect(panel(page)).toContain('Unauthorized')
    expect(panel(page)).toMatch(/\d\d:00:00 sonrasında kendiliğinden sürecek/)
    expect(panel(page, 'Email')).not.toContain('durdu')
    await api.answer(replies.sending)
    expect(panel(page)).not.toContain('durdu')
  })

  test('kanalda bekleyen mesaj kalmadıysa yazmaz', async () => {
    const { page } = await open(view({ sent: 135 }, { paused: replies.paused.body.paused }))
    expect(panel(page)).not.toContain('durdu')
  })
})

describe('ne gönderildi', () => {
  const sent = (page: VueWrapper) => page.get('[aria-labelledby=sent]').text()

  test("brief, kitle, iki metin ve kaynakları salt okunur durur", async () => {
    const { page } = await open(replies.completed)
    for (const text of [saved.brief, 'İzmir', 'Mock LLM çıkardı', 'Mock LLM yazdı', saved.sms_body, saved.email_subject, saved.email_body]) {
      expect(sent(page)).toContain(text)
    }
  })

  test('seçilmeyen kanal görünmez', async () => {
    const { page } = await open(view({ sent: 135 }, { ...completed, send_email: false }))
    expect(sent(page)).toContain(saved.sms_body)
    expect(sent(page)).not.toContain('Email')
    expect(page.find('[aria-label="Email gönderimi"]').exists()).toBe(false)
  })
})
