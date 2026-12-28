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

export type CampaignStatus = 'draft' | 'sending' | 'completed'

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
  status: CampaignStatus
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
  /** Şu an duran kanallar; süre dolunca gönderim kendiliğinden sürer. */
  paused: Partial<Record<Channel, Pause>>
}

export interface Pause {
  until: string
  /** Provider'ın cevabı. */
  reason: string
}

/** GET /api/campaigns: son 20 kampanya, en yenisi üstte. */
export interface RecentCampaign {
  id: number
  /** Yalnızca başı. */
  brief: string
  status: CampaignStatus
  created_at: string
  approved_at: string | null
  sms_sent: number
  sms_total: number
  email_sent: number
  email_total: number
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

const offline = () => new Rejection({ code: 'offline', error: 'Sunucuya ulaşılamadı, tekrar deneyin' })

/** Başarısız her cevabı ve bağlantı hatasını Rejection olarak fırlatır. */
async function send(method: string, path: string, body?: unknown, signal: AbortSignal | null = null): Promise<Response> {
  let rejection: RejectionBody
  try {
    const response = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? null : JSON.stringify(body),
      signal,
    })
    if (response.ok) return response
    rejection = await response.json()
  } catch {
    throw offline()
  }
  throw new Rejection(rejection)
}

/** signal iptal olursa bağlantı kopmuş sayılır. */
export async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await send(method, path, body, signal)
  try {
    return await response.json()
  } catch {
    throw offline() // cevap yarıda kaldı
  }
}

export type Field = 'sms_body' | 'email_subject' | 'email_body'

/** Metin üretilirken gelen olaylar. done ve error'dan sonra olay gelmez. */
export type GenerateEvent =
  | { name: 'text'; data: { field: Field; text: string } }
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

/** Üretim sürerken ekrana düşenler: yeni bir parça veya "metin baştan yazılıyor". */
export interface Progress {
  text(field: Field, text: string): void
  restart(): void
}

/** Tek kanalın metnini yazdırır ve kaydedilen kampanyayı döner. request "Ne değişsin?" isteğidir. */
export async function generate(id: number, body: { version: number; channel: Channel; request?: string }, progress: Progress): Promise<Campaign> {
  const response = await send('POST', `/api/campaigns/${id}/generate`, body)
  try {
    if (response.body) {
      for await (const event of readEvents(response.body)) {
        if (event.name === 'done') return event.data
        if (event.name === 'error') throw new Rejection(event.data)
        if (event.name === 'restart') progress.restart()
        else progress.text(event.data.field, event.data.text)
      }
    }
  } catch (error) {
    if (error instanceof Rejection) throw error
  }
  // done gelmeden kopan bağlantıda metin kaydedilmiş de olabilir.
  throw new Rejection({ code: 'connection_lost', error: 'Bağlantı koptu. Metin kaydedilmiş olabilir, yenileyip bakın' })
}
