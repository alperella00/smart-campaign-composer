// Ekran testlerinin ortak yardımcıları.
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { vi } from 'vitest'
import { replies, type Reply } from '../testdata'
import type { CampaignView, Field } from './api'
import App from './App.vue'

/** Metni olmayan taslağın GET ile okunan hali. Numarası, akan metin örneklerinin kampanyasıdır. */
export const opened: Reply<CampaignView> = {
  status: 200,
  body: { ...replies.ready.body, ...replies.created.body, id: replies.ready.body.id },
}

const noCampaigns: Reply<unknown> = { status: 200, body: { campaigns: [] } }

/**
 * Ağın yerine geçer: istekler calls'ta birikir, cevabı test answer ile verir. Son kampanyalar
 * listesi ayrıdır, calls'a girmez: cevabı recent'tir ve hemen gelir, 'offline' ise ulaşılamaz.
 */
export function server(recent: Reply<unknown> | 'offline' = noCampaigns) {
  const calls: { method: string; path: string; body: unknown }[] = []
  const waiting: { resolve: (r: Response) => void; reject: (e: Error) => void }[] = []
  const listed = vi.fn(async () => {
    if (recent === 'offline') throw new TypeError('Failed to fetch')
    return new Response(JSON.stringify(recent.body), { status: recent.status })
  })
  vi.stubGlobal('fetch', (path: string, init: RequestInit) => {
    if (init.method === 'GET' && path === '/api/campaigns') return listed()
    calls.push({ method: init.method ?? '', path, body: init.body ? JSON.parse(init.body as string) : undefined })
    return new Promise<Response>((resolve, reject) => {
      waiting.push({ resolve, reject })
      init.signal?.addEventListener('abort', () => reject(new DOMException('süre doldu', 'TimeoutError')))
    })
  })
  const next = () => {
    const request = waiting.shift()
    if (!request) throw new Error('cevap bekleyen istek yok')
    return request
  }
  return {
    calls,
    listed,
    async answer(reply: Reply<unknown>) {
      next().resolve(new Response(JSON.stringify(reply.body), { status: reply.status }))
      await flushPromises()
    },
    /** Akan cevabı başlatır; olaylar push ile gelir. */
    stream() {
      let out!: ReadableStreamDefaultController<Uint8Array>
      next().resolve(new Response(new ReadableStream<Uint8Array>({ start: (controller) => void (out = controller) })))
      return {
        async push(raw: string) {
          out.enqueue(new TextEncoder().encode(raw))
          await flushPromises()
        },
        async close() {
          out.close()
          await flushPromises()
        },
        async drop() {
          out.error(new TypeError('network error'))
          await flushPromises()
        },
      }
    },
    async drop() {
      next().reject(new TypeError('Failed to fetch'))
      await flushPromises()
    },
  }
}

export const brief = (page: VueWrapper) => page.get<HTMLTextAreaElement>('#brief')

export function button(page: Pick<VueWrapper, 'findAll' | 'text'>, text: string) {
  const found = page.findAll('button').find((b) => b.text() === text)
  if (!found) throw new Error(`"${text}" düğmesi yok: ${page.text()}`)
  return found
}

export function channel(page: VueWrapper, name: string) {
  const label = page.findAll('label').find((l) => l.text().startsWith(name))
  if (!label) throw new Error(`${name} kutusu yok`)
  return label.get<HTMLInputElement>('input')
}

/** Kanalın kartı. */
export const card = (page: VueWrapper, name: 'SMS' | 'Email') => page.get(`[aria-label="${name} metni"]`)
/** Metin kutusu. */
export const box = (page: VueWrapper, field: Field) => page.get<HTMLTextAreaElement>(`#${field}`)

/** Kayıtlı taslağı adresindeki numarayla açar. */
export async function open(reply: Reply<CampaignView> = opened) {
  history.replaceState(null, '', `/?campaign=${reply.body.id}`)
  const api = server()
  const page = mount(App)
  await api.answer(reply)
  return { api, page }
}
