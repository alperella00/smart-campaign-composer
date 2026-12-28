import {
  type Approval,
  type Campaign,
  type CampaignView,
  type CampaignWithReach,
  type Channel,
  type Field,
  generate,
  type Preview,
  type Reach,
  Rejection,
  request,
} from './api'
import { type Longest, longest } from './text'

/** Bir işin ve hatasının ekrandaki yeri. */
export type Place = 'page' | 'brief' | 'channels' | 'save' | 'approve' | Channel

const allChannels: Channel[] = ['sms', 'email']
export const channelFields: Record<Channel, Field[]> = { sms: ['sms_body'], email: ['email_subject', 'email_body'] }

/** Kutudan en son çıkan metin. mine: kaydedilmemişti, "Yenile" yerine başkasını getirdi. */
export interface Previous {
  texts: Partial<Record<Field, string>>
  mine: boolean
}

const emptyTexts = (): Record<Field, string> => ({ sms_body: '', email_subject: '', email_body: '' })

/**
 * Ekranın bütün durumu. saved veritabanındaki son haldir ve yalnızca API'nin cevabıyla
 * değişir; brief, channels ve texts ise ekrandaki kutulardır, kaydedilene kadar ondan farklı olabilir.
 */
export class CampaignState {
  saved: Campaign | null = null
  reach: Reach | null = null
  previews: Record<Channel, Preview> | null = null
  brief = ''
  channels: Record<Channel, boolean> = { sms: true, email: true }
  texts = emptyTexts()
  previous: Partial<Record<Channel, Previous>> = {}
  /** "Ne değişsin?" kutuları. */
  requests: Record<Channel, string> = { sms: '', email: '' }
  /** Kitle bütün kullanıcıları seçiyorsa ayrıca istenen onay. Kitle yeniden okununca sıfırlanır. */
  everyoneConfirmed = false
  /** Akan metin. saved'dan ayrıdır; üretim başarısız olunca atılır ve kayıtlı metin geri görünür. */
  writing: { channel: Channel; texts: Record<Field, string> } | null = null
  /** Onaydan sonraki sayılar ve duran kanallar; onaydan hemen sonra henüz bilinmez. */
  sending: Pick<CampaignView, 'messages' | 'paused'> | null = null
  /** Son sayılar alınamadı, ekrandakiler eski. */
  disconnected = false
  busy: Place | null = null
  problems: Partial<Record<Place, Rejection>> = {}

  get briefChanged(): boolean {
    return this.saved !== null && this.brief !== this.saved.brief
  }

  /** Metni üretilecek kanallar. */
  get selected(): Channel[] {
    return allChannels.filter((channel) => this.channels[channel])
  }

  hasText(channel: Channel): boolean {
    return channelFields[channel].some((field) => this.texts[field] !== '')
  }

  /** Kutuda görünen metin. */
  text(channel: Channel, field: Field): string {
    return this.writing?.channel === channel ? this.writing.texts[field] : this.texts[field]
  }

  /** Kutuda görünen metnin en uzun alıcıdaki hali. */
  longest(channel: Channel, field: Field): Longest {
    return longest(this.text(channel, field), this.previews?.[channel].longest ?? [])
  }

  /** Kanalın kaydedilmemiş alanları. */
  unsaved(channel: Channel): Field[] {
    const { saved } = this
    return saved ? channelFields[channel].filter((field) => this.texts[field] !== saved[field]) : []
  }

  get textsChanged(): boolean {
    return allChannels.some((channel) => this.unsaved(channel).length > 0)
  }

  /** Sayfa açılırken ve "Yenile"de çağrılır; hata, basılan düğmenin yerinde görünür. Yazılan hiçbir şey silinmez. */
  load(id: number, place: Place = 'page'): Promise<void> {
    return this.run(place, async () => {
      const view = await request<CampaignView>('GET', `/api/campaigns/${id}`)
      const keep = this.briefChanged
      const mine = allChannels.filter((channel) => this.unsaved(channel).length > 0)
      this.show(view)
      for (const channel of allChannels) this.fill(channel, view, mine.includes(channel))
      this.reach = view.reach
      this.previews = view.previews
      this.sending = view
      this.everyoneConfirmed = false
      if (!keep) this.brief = view.brief
      this.problems = {}
    })
  }

  /** Brief'ten kitleyi çıkarır. Kural çıkmazsa kayıtlı kampanya da kutudaki brief de olduğu gibi kalır. */
  submitBrief(): Promise<void> {
    return this.run('brief', async () => {
      const { saved, brief } = this
      const reply = saved
        ? await request<CampaignWithReach>('PUT', `/api/campaigns/${saved.id}/brief`, { version: saved.version, brief })
        : await request<CampaignWithReach>('POST', '/api/campaigns', { brief })
      this.show(reply)
      this.reach = reply.reach
      this.previews = reply.previews
      this.everyoneConfirmed = false
      // Eski metinler, alttakiler ve hataları birlikte gider; ekran bunu önceden yazar.
      this.texts = { sms_body: reply.sms_body, email_subject: reply.email_subject, email_body: reply.email_body }
      this.previous = {}
      this.problems = {}
      history.replaceState(null, '', `/?campaign=${reply.id}`) // sayfa yenilenince aynı kampanya açılır
    })
  }

  setChannel(channel: Channel, on: boolean): Promise<void> {
    return this.run('channels', async () => {
      const { saved } = this
      if (!saved) return
      this.channels[channel] = on
      try {
        this.show(await request<Campaign>('PATCH', `/api/campaigns/${saved.id}`, { version: saved.version, [`send_${channel}`]: on }))
      } finally {
        this.showChannels() // kayıt başarısızsa kutu kayıtlı haline döner
      }
    })
  }

  /** "Kaydet": iki kanalın kaydedilmemiş metni tek istekle gider. */
  save(): Promise<void> {
    return this.run('save', () => this.saveTexts(allChannels))
  }

  /**
   * Görülen sürümü onaylar, gönderim başlar. Cevap yolda kaybolursa tekrar basmak güvenlidir:
   * aynı sürümün ikinci onayı yeni mesaj oluşturmaz, ilkinin sonucunu alır.
   */
  approve(): Promise<void> {
    return this.run('approve', async () => {
      const { saved } = this
      if (!saved) return
      const { approved_at } = await request<Approval>('POST', `/api/campaigns/${saved.id}/approve`, {
        version: saved.version,
        confirm_all: this.everyoneConfirmed,
      })
      this.sending = null // taslakken okunan sayılar 0'dı
      this.show({ ...saved, status: 'sending', approved_at })
    })
  }

  /**
   * Gönderim sürerken saniyede bir çağrılır. Başarısız olursa son sayılar ekranda kalır, çünkü
   * 0 "hiçbir şey gitmedi" gibi okunurdu. Cevap vermeyen sunucu da 5 saniyede kopmuş sayılır.
   */
  async refresh(): Promise<void> {
    if (!this.saved) return
    try {
      const view = await request<CampaignView>('GET', `/api/campaigns/${this.saved.id}`, undefined, AbortSignal.timeout(5000))
      this.show(view)
      this.sending = view
      this.disconnected = false
    } catch (error) {
      if (!(error instanceof Rejection)) throw error
      this.disconnected = true
    }
  }

  /** Alttaki metni kutuya alıp kaydeder, kutudaki alta iner. */
  restore(channel: Channel): Promise<void> {
    return this.run(channel, async () => {
      const previous = this.previous[channel]
      if (!previous) return
      delete this.previous[channel]
      this.fill(channel, previous.texts, false)
      await this.saveTexts([channel])
    })
  }

  /** "Ne değişsin?": metnin tamamı yeniden yazılır, istek başarısız olursa kutusunda kalır. */
  change(channel: Channel): Promise<void> {
    return this.run(channel, async () => {
      await this.write(channel, this.requests[channel])
      this.requests[channel] = ''
    })
  }

  /** Metinleri sırayla yazdırır; her istek bir öncekinden dönen sürümle gider. */
  async generate(channels: Channel[]): Promise<void> {
    for (const channel of channels) {
      await this.run(channel, () => this.write(channel))
      const problem = this.problems[channel]
      if (problem && !isAboutThisText(problem.code)) return
    }
  }

  /** Kaydedilmemiş metni önce kaydeder; yoksa Claude eskisini görür, yazılan da ezilirdi. */
  private async write(channel: Channel, request?: string): Promise<void> {
    await this.saveTexts(allChannels)
    const { saved } = this
    if (!saved) return
    const restart = () => {
      this.writing = { channel, texts: emptyTexts() }
    }
    restart()
    try {
      const done = await generate(saved.id, { version: saved.version, channel, ...(request !== undefined && { request }) }, {
        text: (field, text) => {
          if (this.writing) this.writing.texts[field] += text
        },
        restart,
      })
      this.show(done)
      this.fill(channel, done, false)
    } finally {
      this.writing = null
    }
  }

  private async saveTexts(channels: Channel[]): Promise<void> {
    const { saved } = this
    const edit = Object.fromEntries(channels.flatMap((channel) => this.unsaved(channel)).map((field) => [field, this.texts[field]]))
    if (!saved || Object.keys(edit).length === 0) return
    // Kutulara dokunulmaz: istek giderken yazılanlar kaydedilmemiş olarak kalır.
    this.show(await request<Campaign>('PATCH', `/api/campaigns/${saved.id}`, { version: saved.version, ...edit }))
  }

  /** Kutuya yeni metin koyar; içindeki kaybolmaz, alta iner. */
  private fill(channel: Channel, next: Previous['texts'], mine: boolean): void {
    const fields = channelFields[channel]
    if (fields.every((field) => this.texts[field] === next[field])) return
    if (this.hasText(channel)) {
      this.previous[channel] = { texts: Object.fromEntries(fields.map((field) => [field, this.texts[field]])), mine }
    }
    for (const field of fields) this.texts[field] = next[field] ?? ''
  }

  private show(campaign: Campaign): void {
    this.saved = campaign
    this.showChannels()
  }

  private showChannels(): void {
    if (this.saved) this.channels = { sms: this.saved.send_sms, email: this.saved.send_email }
  }

  /** Aynı anda tek iş çalışır; çift tıklamada ikinci istek hiç gitmez. */
  private async run(place: Place, work: () => Promise<void>): Promise<void> {
    if (this.busy) return
    this.busy = place
    delete this.problems[place]
    try {
      await work()
    } catch (error) {
      if (!(error instanceof Rejection)) throw error
      this.problems[place] = error
    } finally {
      this.busy = null
    }
  }
}

/**
 * Hata yalnızca bu metni mi ilgilendiriyor? Öyleyse sıradaki kanal yine denenir. Yanlış key,
 * ulaşılamayan Claude veya sunucu ve reddedilen kampanya (eski sürüm gibi) onu da durdururdu.
 */
function isAboutThisText(code: string): boolean {
  return code.startsWith('llm_') && code !== 'llm_unauthorized' && code !== 'llm_unavailable'
}
