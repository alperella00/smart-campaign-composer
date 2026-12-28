// Metni ekranda bir alıcı için doldurur ve sayar. Go'daki fill ile aynı sonucu vermelidir;
// ikisini text.test.ts karşılaştırır. Onayda son sözü yine Go söyler.
import type { Field, Person } from './api'

/** En fazla karakter, doldurulmuş metinde. Go'daki maxSMS ve maxSubject. */
export const limits: Partial<Record<Field, number>> = { sms_body: 160, email_subject: 80 }

const nameless = 'değerli müşterimiz'

export function fill(template: string, person: Person): string {
  const atStart = template.trimStart().startsWith('{{first_name}}')
  const name = person.first_name ?? (atStart ? `D${nameless.slice(1)}` : nameless)
  return template.replace(/\{\{(first_name|city)\}\}/g, (_, field) => (field === 'city' ? person.city : name))
}

/** Unicode karakter sayısı. JavaScript'in length'i emojiyi iki sayardı. */
export function countCharacters(text: string): number {
  return [...text].length
}

export interface Longest {
  length: number
  /** En uzun sonucu veren alıcı. Metinde değişken veya kitlede alıcı yoksa null. */
  person: Person | null
}

/** Metnin, alıcılar arasında en uzun çıkan hali. */
export function longest(template: string, people: Person[]): Longest {
  const raw = { length: countCharacters(template), person: null }
  if (!/\{\{(first_name|city)\}\}/.test(template)) return raw
  const [first, ...rest] = people.map((person) => ({ length: countCharacters(fill(template, person)), person }))
  if (!first) return raw
  return rest.reduce((best, next) => (next.length > best.length ? next : best), first)
}
