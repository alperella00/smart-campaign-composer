import { afterEach, expect, test, vi } from 'vitest'
import { replies, type Reply } from '../testdata'
import { type GenerateEvent, readEvents, Rejection, request } from './api'

afterEach(() => vi.unstubAllGlobals())

/** Ham cevabı size byte'lık parçalar halinde verir. */
function streamOf(raw: string, size: number, cancelled = () => {}) {
  const bytes = new TextEncoder().encode(raw)
  let at = 0
  return new ReadableStream<Uint8Array>({
    pull(controller) {
      if (at >= bytes.length) return controller.close()
      controller.enqueue(bytes.slice(at, (at += size)))
    },
    cancel: cancelled,
  })
}

async function collect(raw: string, size: number) {
  const events: GenerateEvent[] = []
  for await (const event of readEvents(streamOf(raw, size))) events.push(event)
  return events
}

function answer(reply: Reply<unknown>) {
  const fetch = vi.fn(async () => new Response(JSON.stringify(reply.body), { status: reply.status }))
  vi.stubGlobal('fetch', fetch)
  return fetch
}

test('akan metin nereden bölünürse bölünsün aynı okunur', async () => {
  const raw = replies.streams.email
  const whole = await collect(raw, raw.length * 4)
  const done = whole.at(-1)
  if (done?.name !== 'done') throw new Error('son olay done değil')
  let shown = ''
  for (const event of whole) if (event.name === 'text') shown += event.data.text
  expect(shown).toBe(done.data.email_subject + done.data.email_body)
  expect(shown).toContain('özel bir fırsatımız') // iki byte'lık harfler de bölünmüş olsun
  // 1 byte'lık parçalar her harfin ve her olayın ortasından geçer.
  for (const size of [1, 2, 3, 7, 64]) expect(await collect(raw, size)).toEqual(whole)
})

test('düzeltilen, reddedilen ve yarıda kesilen metnin olayları', async () => {
  const names = async (raw: string) => {
    const all = (await collect(raw, 5)).map((event) => event.name)
    return all.filter((name, i) => name !== all[i - 1]).join(' ')
  }
  expect(await names(replies.streams.corrected)).toBe('text restart text done')
  expect(await names(replies.streams.invalid)).toBe('text restart text error')
  expect(await names(replies.streams.cut)).toBe('text error')
})

test('okuma yarıda bırakılınca istek kesilir', async () => {
  const cancelled = vi.fn()
  for await (const _ of readEvents(streamOf(replies.streams.sms, 20, cancelled))) break
  expect(cancelled).toHaveBeenCalledOnce()
})

test('istek JSON olarak gider, cevap olduğu gibi döner', async () => {
  const fetch = answer(replies.created)
  expect(await request('POST', '/api/campaigns', { brief: "İzmir'dekiler" })).toEqual(replies.created.body)
  expect(fetch).toHaveBeenCalledWith('/api/campaigns', expect.objectContaining({ method: 'POST', body: `{"brief":"İzmir'dekiler"}` }))
})

test("API'nin reddi koduyla ve sorunlarıyla fırlatılır", async () => {
  const reply = replies.rejected.not_ready
  answer(reply)
  const error = await request('POST', '/api/campaigns/1/approve', { version: 2 }).catch((e: unknown) => e)
  expect(error).toBeInstanceOf(Rejection)
  expect(error).toMatchObject({ code: 'not_ready', message: reply.body.error, problems: reply.body.problems })
  expect(reply.body.problems).not.toHaveLength(0)
})
