import type { Approval, Campaign, CampaignView, CampaignWithReach, Person, RecentCampaign, RejectionBody } from '../src/api'

export interface Reply<T> {
  status: number
  body: T
}

/** replies.ts'in tipi. Go testi API'de olmayan veya burada yazmayan alan üretirse vue-tsc düşer. */
export interface Samples {
  created: Reply<CampaignWithReach>
  created_everyone: Reply<CampaignWithReach>
  created_with_every_condition: Reply<CampaignWithReach>
  edited: Reply<Campaign>
  ready: Reply<CampaignView>
  approved: Reply<Approval>
  sending: Reply<CampaignView>
  paused: Reply<CampaignView>
  completed: Reply<CampaignView>
  recent: Reply<{ campaigns: RecentCampaign[] }>
  rejected: Record<
    | 'already_approved'
    | 'bad_input'
    | 'generating'
    | 'llm_unauthorized'
    | 'llm_unavailable'
    | 'needs_clarification'
    | 'needs_confirm_all'
    | 'not_found'
    | 'not_ready'
    | 'stale_version',
    Reply<RejectionBody>
  >
  /** Onayın yazdığı mesajlar; ekranın doldurması aynı sonucu vermeli. */
  fills: { template: string; person: Person; text: string; length: number }[]
  /** Akan cevabın ham hali. */
  streams: Record<'sms' | 'email' | 'corrected' | 'cut' | 'invalid', string>
}
