import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { replies } from '../testdata'
import type { RecentCampaign } from './api'
import App from './App.vue'
import { brief, button, open, opened, server } from './test-helpers'

enableAutoUnmount(afterEach)
beforeEach(() => history.replaceState(null, '', '/'))
afterEach(() => vi.unstubAllGlobals())

const row: RecentCampaign = {
  id: 12, brief: "İstanbul'da sepetini bırakanlara %30 indirim", status: 'completed',
  created_at: '2018-06-14T12:00:00Z', approved_at: '2018-06-15T12:00:00Z', sms_sent: 1132, sms_total: 1135, email_sent: 150, email_total: 153,
}
const start = async (recent: Parameters<typeof server>[0]) => {
  const api = server(recent)
  const page = mount(App)
  await flushPromises()
  return { api, page, rows: page.findAll('[aria-labelledby=recent] a') }
}
const list = (...campaigns: RecentCampaign[]) => ({ status: 200, body: { campaigns } })

test("API'nin sırasıyla görünür, satır kampanyanın adresine götürür", async () => {
  const { page, rows } = await start(replies.recent)
  const { campaigns } = replies.recent.body
  expect(campaigns.length).toBeGreaterThan(1)
  expect(rows.map((r) => r.attributes('href'))).toEqual(campaigns.map((c) => `/?campaign=${c.id}`))
  expect(page.find('#brief').exists()).toBe(true)
})

test('onaylanan kampanyada durum, onay tarihi ve kanal başına sayı yazar', async () => {
  const { rows } = await start(list(row, { ...row, id: 11, status: 'sending', email_sent: 0, email_total: 0 }))
  const [done, sending] = rows.map((r) => r.text())
  expect(done).toContain(row.brief)
  expect(done).toContain('Tamamlandı')
  expect(done).toContain('15 Haz 2018')
  expect(done).toContain('SMS 1.132 / 1.135 · Email 150 / 153')
  expect(sending).toContain('Gönderiliyor')
  expect(sending).toMatch(/SMS 1\.132 \/ 1\.135$/) // seçilmeyen kanal yazmaz
})

test('taslakta açılış tarihi yazar, sayı yazmaz', async () => {
  const { rows } = await start(list({ ...row, status: 'draft', approved_at: null, sms_sent: 0, sms_total: 0, email_sent: 0, email_total: 0 }))
  expect(rows[0]?.text()).toContain('Taslak')
  expect(rows[0]?.text()).toContain('14 Haz 2018')
  expect(rows[0]?.text()).not.toMatch(/SMS|Email/)
})

test('hiç kampanya yoksa başlığı da çıkmaz', async () => {
  const { page } = await start(list())
  expect(page.text()).not.toContain('Son kampanyalar')
})

test.each([
  ['ulaşılamıyor', 'offline' as const],
  ['hata veriyor', { status: 500, body: { code: 'internal', error: 'Beklenmeyen bir hata oldu' } }],
])('sunucu %s: liste okunamazsa brief yine gönderilir', async (_, recent) => {
  const { api, page } = await start(recent)
  expect(page.text()).toContain('Liste şu an okunamadı')
  expect(page.find('[role=alert]').exists()).toBe(false)
  await brief(page).setValue('Herkese %30 indirim')
  await page.get('form').trigger('submit')
  expect(api.calls).toEqual([{ method: 'POST', path: '/api/campaigns', body: { brief: 'Herkese %30 indirim' } }])
  await api.answer({ ...opened, status: 201 })
  expect(page.text()).not.toContain('Son kampanyalar')
  expect(button(page, 'Metinleri üret').exists()).toBe(true)
})

test('adreste kampanya varken liste ne istenir ne görünür, açılamasa da', async () => {
  for (const reply of [opened, replies.completed]) {
    const { api, page } = await open(reply)
    expect(api.listed).not.toHaveBeenCalled()
    expect(page.text()).not.toContain('Son kampanyalar')
  }
  history.replaceState(null, '', '/?campaign=999')
  const api = server(replies.recent)
  const page = mount(App)
  await api.answer(replies.rejected.not_found)
  expect(api.listed).not.toHaveBeenCalled()
  expect(page.text()).not.toContain('Son kampanyalar')
})
