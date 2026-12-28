import { type Campaign, type CampaignView, type CampaignWithReach, type Channel, type Reach, Rejection, request } from './api'

/** Bir işin ve hatasının ekrandaki yeri. */
export type Place = 'page' | 'brief' | 'channels'

export interface Problem {
  place: Place
  code: string
  message: string
}

/**
 * Ekranın bütün durumu. saved veritabanındaki son haldir ve yalnızca API'nin cevabıyla
 * değişir; brief ve channels ise ekrandaki kutulardır, kaydedilene kadar ondan farklı olabilir.
 */
export class CampaignState {
  saved: Campaign | null = null
  reach: Reach | null = null
  brief = ''
  channels: Record<Channel, boolean> = { sms: true, email: true }
  busy: Place | null = null
  problem: Problem | null = null

  get briefChanged(): boolean {
    return this.saved !== null && this.brief !== this.saved.brief
  }

  /** Sayfa açılırken ve "Yenile"de çağrılır. Kutudaki kaydedilmemiş brief silinmez. */
  load(id: number): Promise<void> {
    // "Yenile" başarısız olursa hatası, basılan düğmenin yerinde görünür.
    return this.run(this.problem?.place ?? 'page', async () => {
      const view = await request<CampaignView>('GET', `/api/campaigns/${id}`)
      const keep = this.briefChanged
      this.show(view)
      this.reach = view.reach
      if (!keep) this.brief = view.brief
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
    this.problem = null
    try {
      await work()
    } catch (error) {
      if (!(error instanceof Rejection)) throw error
      this.problem = { place, code: error.code, message: error.message }
    } finally {
      this.busy = null
    }
  }
}
