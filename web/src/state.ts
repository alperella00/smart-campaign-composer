import {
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

/** Bir işin ve hatasının ekrandaki yeri. */
export type Place = 'page' | 'brief' | 'channels' | Channel

const emptyTexts = (): Record<Field, string> => ({ sms_body: '', email_subject: '', email_body: '' })

/**
 * Ekranın bütün durumu. saved veritabanındaki son haldir ve yalnızca API'nin cevabıyla
 * değişir; brief ve channels ise ekrandaki kutulardır, kaydedilene kadar ondan farklı olabilir.
 */
export class CampaignState {
  saved: Campaign | null = null
  reach: Reach | null = null
  previews: Record<Channel, Preview> | null = null
  brief = ''
  channels: Record<Channel, boolean> = { sms: true, email: true }
  /** Akan metin. saved'dan ayrıdır; üretim başarısız olunca atılır ve kayıtlı metin geri görünür. */
  writing: { channel: Channel; texts: Record<Field, string> } | null = null
  busy: Place | null = null
  problems: Partial<Record<Place, Rejection>> = {}

  get briefChanged(): boolean {
    return this.saved !== null && this.brief !== this.saved.brief
  }

  /** Metni üretilecek kanallar. */
  get selected(): Channel[] {
    const channels: Channel[] = ['sms', 'email']
    return channels.filter((channel) => this.channels[channel])
  }

  hasText(channel: Channel): boolean {
    const { saved } = this
    if (!saved) return false
    return (channel === 'sms' ? saved.sms_body : saved.email_subject + saved.email_body) !== ''
  }

  /** Kutuda görünen metin. */
  text(channel: Channel, field: Field): string {
    if (this.writing?.channel === channel) return this.writing.texts[field]
    return this.saved?.[field] ?? ''
  }

  /** Sayfa açılırken ve "Yenile"de çağrılır; hata, basılan düğmenin yerinde görünür. Yazılan brief silinmez. */
  load(id: number, place: Place = 'page'): Promise<void> {
    return this.run(place, async () => {
      const view = await request<CampaignView>('GET', `/api/campaigns/${id}`)
      const keep = this.briefChanged
      this.show(view)
      this.reach = view.reach
      this.previews = view.previews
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
      this.problems = {} // eski metinlerin hataları da metinlerle birlikte gider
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

  /** Metinleri sırayla yazdırır; her istek bir öncekinden dönen sürümle gider. */
  async generate(channels: Channel[]): Promise<void> {
    for (const channel of channels) {
      await this.run(channel, () => this.write(channel))
      const problem = this.problems[channel]
      if (problem && !isAboutThisText(problem.code)) return
    }
  }

  private async write(channel: Channel): Promise<void> {
    const { saved } = this
    if (!saved) return
    const restart = () => {
      this.writing = { channel, texts: emptyTexts() }
    }
    restart()
    try {
      const done = await generate(saved.id, { version: saved.version, channel }, {
        text: (field, text) => {
          if (this.writing) this.writing.texts[field] += text
        },
        restart,
      })
      this.show(done)
    } finally {
      this.writing = null
    }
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
