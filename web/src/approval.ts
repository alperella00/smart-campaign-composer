// Onayın neden kapalı olduğunu bulur. Pazarlamacı bunları yazarken görsün diye ekranda da
// bakılır; onayda son sözü yine Go söyler.
import type { Channel, Field } from './api'
import { channelNames } from './describe'
import type { CampaignState } from './state'
import { limits } from './text'

/** Kanalın uzunluğu sınırlı olan alanı. */
export const limitedField: Record<Channel, Field> = { sms: 'sms_body', email: 'email_subject' }
const limitedName: Record<Channel, string> = { sms: 'SMS', email: 'Email konusu' }

/** Metinle ilgili nedenler. Liste boşsa kayıtlı metin kontrolden geçmiştir. */
export function textProblems(campaign: CampaignState): string[] {
  const { saved, writing } = campaign
  const problems: string[] = []
  if (writing) problems.push(`${channelNames[writing.channel]} yazılıyor, bitmesini bekle`)
  if (campaign.textsChanged) problems.push('Önce kaydet, kutudaki metin henüz kayıtlı değil')
  // Backend'in bulduğu sorunlar kayıtlı metnindir; kutudaki değiştiyse eskimiştir.
  if (saved && !writing && !campaign.textsChanged) problems.push(...saved.problems)
  for (const channel of campaign.selected) {
    const { length, person } = campaign.longest(channel, limitedField[channel])
    const limit = limits[limitedField[channel]] ?? Infinity
    if (length > limit) problems.push(`${limitedName[channel]} ${person ? 'en uzun alıcıda ' : ''}${length} karakter, sınır ${limit}`)
  }
  return problems
}

/** Onayı kapatan bütün nedenler. */
export function blockers(campaign: CampaignState): string[] {
  const { reach, selected } = campaign
  const problems: string[] = []
  if (campaign.briefChanged) problems.push('Brief kaydedilmedi, önce kitleyi yeniden çıkar')
  if (reach && selected.length > 0 && selected.every((channel) => reach[channel] === 0)) {
    problems.push('Seçilen kanallarda ulaşılabilen kimse yok')
  }
  if (reach?.everyone && !campaign.everyoneConfirmed) problems.push('Kitle bütün kullanıcıları seçiyor, aşağıdaki kutuyu işaretle')
  return [...problems, ...textProblems(campaign)]
}
