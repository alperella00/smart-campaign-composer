// Go API'siyle konuşan tek dosya. Tipler Go'daki json alanlarıyla aynıdır: testdata'daki
// örnek cevapları Go testi gerçek API'den yazar, vue-tsc de onları bu tiplerle karşılaştırır.

export type Channel = 'sms' | 'email'

export type MessageStatus = 'queued' | 'retry_wait' | 'sending' | 'sent' | 'failed' | 'unknown' | 'skipped'

export type Condition =
  | { type: 'city'; op: 'in' | 'not_in'; values: string[] }
  | { type: 'event'; event: 'cart_add' | 'purchase'; op: 'at_least' | 'at_most'; count: number; within_days: number }
  | { type: 'age'; min?: number; max?: number }
  | { type: 'gender'; value: 'female' | 'male' }

export interface Rule {
  audience: 'filtered' | 'all'
  conditions: Condition[]
}

/** Kampanyayı değiştiren her cevap. */
export interface Campaign {
  id: number
  brief: string
  rule: Rule
  send_sms: boolean
  send_email: boolean
  sms_body: string
  email_subject: string
  email_body: string
  /** Model adı, 'mock' veya 'human' (elle düzenlendi). Bilinmiyorsa boş. */
  rule_source: string
  sms_source: string
  email_source: string
  version: number
  status: 'draft' | 'sending' | 'completed'
  approved_at: string | null
  generating: boolean
  /** Onayı durduran sorunlar. */
  problems: string[]
  /** Onayı durdurmayan uyarılar. */
  warnings: string[]
  notice: string
}

export interface Reach {
  matched: number
  sms: number
  email: number
  /** Bütün kullanıcılar. */
  total: number
  everyone: boolean
}

export interface Person {
  first_name: string | null
  city: string
}

/** Bir kanalın metnini doldurup saymak için o kanalın alıcıları. */
export interface Preview {
  example: Person | null
  /** Hangi metin yazılırsa yazılsın en uzun sonucu bunlardan biri verir. Alıcı yoksa boş. */
  longest: Person[]
}

/** Yeni kampanya ve brief değiştirme cevabı. */
export interface CampaignWithReach extends Campaign {
  reach: Reach
  previews: Record<Channel, Preview>
}

/** GET /api/campaigns/{id}. reach ve previews yalnızca taslakta doludur. */
export interface CampaignView extends Campaign {
  reach: Reach | null
  previews: Record<Channel, Preview> | null
  messages: Record<Channel, Record<MessageStatus, number>>
}

export interface Approval {
  campaign_id: number
  approved_at: string
  sms: number
  email: number
}

export interface RejectionBody {
  code: string
  error: string
  problems?: string[]
}

/** API'nin reddi; ulaşılamıyorsa code 'offline'dır. message pazarlamacıya olduğu gibi gösterilir. */
export class Rejection extends Error {
  readonly code: string
  readonly problems: string[]

  constructor(body: RejectionBody) {
    super(body.error)
    this.code = body.code
    this.problems = body.problems ?? []
  }
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let ok: boolean
  let reply: unknown
  try {
    const response = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? null : JSON.stringify(body),
    })
    ok = response.ok
    reply = await response.json()
  } catch {
    // Bağlantı kurulamadı veya cevap yarıda kaldı.
    throw new Rejection({ code: 'offline', error: 'Sunucuya ulaşılamadı, tekrar deneyin' })
  }
  if (!ok) throw new Rejection(reply as RejectionBody)
  return reply as T
}

/** Metin üretilirken gelen olaylar. done ve error'dan sonra olay gelmez. */
export type GenerateEvent =
  | { name: 'text'; data: { field: 'sms_body' | 'email_subject' | 'email_body'; text: string } }
  | { name: 'restart'; data: Record<string, never> }
  | { name: 'done'; data: Campaign }
  | { name: 'error'; data: RejectionBody }

/**
 * Akan cevabı olaylara ayırır. Ağ, metni olayın veya tek bir harfin ortasından bölebilir;
 * yarım harfi TextDecoder, yarım olayı buffer bir sonraki parçaya kadar bekletir.
 */
export async function* readEvents(body: ReadableStream<Uint8Array>): AsyncGenerator<GenerateEvent> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) return
      buffer += decoder.decode(value, { stream: true })
      const events = buffer.split('\n\n')
      buffer = events.pop() ?? ''
      for (const event of events) {
        const [name, data] = event.split('\n')
        yield { name: name?.slice('event: '.length), data: JSON.parse(data?.slice('data: '.length) ?? '') } as GenerateEvent
      }
    }
  } finally {
    // Okuyan yarıda bırakırsa istek de kesilir, Claude boşuna çalışmaz.
    await reader.cancel().catch(() => {})
  }
}
