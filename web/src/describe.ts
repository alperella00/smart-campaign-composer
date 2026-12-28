// Kuralı ve kaynağı pazarlamacının okuyacağı yazıya çevirir.
import type { CampaignStatus, Channel, Condition, MessageStatus, Rule } from './api'

export const channelNames: Record<Channel, string> = { sms: 'SMS', email: 'Email' }

export const campaignStatusNames: Record<CampaignStatus, string> = { draft: 'Taslak', sending: 'Gönderiliyor', completed: 'Tamamlandı' }

/** Ekrandaki sırasıyla mesaj durumları. */
export const statusNames: Record<MessageStatus, string> = {
  sent: 'Gönderildi',
  queued: 'Sırada',
  sending: 'Gönderiliyor',
  retry_wait: 'Tekrar denenecek',
  failed: 'Başarısız',
  unknown: 'Sonucu bilinmiyor',
  skipped: 'Atlandı, izin geri çekilmiş',
}

export interface Label {
  name: string
  value: string
}

const events = { cart_add: 'Sepete ekleme', purchase: 'Alışveriş' }

export function describeRule(rule: Rule): Label[] {
  if (rule.audience === 'all') return [{ name: 'Koşul', value: 'Yok, bütün kullanıcılar' }]
  return rule.conditions.map(describe)
}

function describe(c: Condition): Label {
  switch (c.type) {
    case 'city':
      return { name: 'Şehir', value: c.op === 'in' ? list(c.values, 'disjunction') : `${list(c.values, 'conjunction')} hariç` }
    case 'event':
      return { name: `${events[c.event]}, son ${c.within_days} gün`, value: times(c.op, c.count) }
    case 'age':
      return { name: 'Yaş', value: age(c.min, c.max) }
    case 'gender':
      return { name: 'Cinsiyet', value: c.value === 'female' ? 'Kadın' : 'Erkek' }
  }
}

/** 'disjunction' "İzmir veya Ankara", 'conjunction' "İzmir ve Ankara" yazar. */
function list(values: string[], type: 'disjunction' | 'conjunction'): string {
  return new Intl.ListFormat('tr', { type }).format(values)
}

function times(op: 'at_least' | 'at_most', count: number): string {
  if (op === 'at_least') return `En az ${count} kez`
  return count === 0 ? 'Hiç yok' : `En fazla ${count} kez`
}

function age(min?: number, max?: number): string {
  if (min === undefined) return `En fazla ${max}`
  return max === undefined ? `En az ${min}` : `${min}-${max} arası`
}

/** Kitleyi veya metni kimin ürettiği. did: 'çıkardı' veya 'yazdı'. */
export function describeSource(source: string, did: string): string {
  if (source === '') return 'Kaynağı bilinmiyor'
  if (source === 'human') return 'Elle düzenlendi'
  return `${source === 'mock' ? 'Mock LLM' : source} ${did}`
}

/** "29 Ara 2026 14:20" */
export function formatDate(date: string): string {
  return new Date(date).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })
}

export function formatNumber(n: number): string {
  return n.toLocaleString('tr-TR')
}
