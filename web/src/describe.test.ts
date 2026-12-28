import { expect, test } from 'vitest'
import { replies } from '../testdata'
import type { Condition } from './api'
import { describeRule, describeSource } from './describe'

const filtered = (...conditions: Condition[]) =>
  describeRule({ audience: 'filtered', conditions }).map((label) => `${label.name}: ${label.value}`)

test("API'nin döndüğü her koşul tipi okunur bir yazı olur", () => {
  expect(filtered(...replies.created_with_every_condition.body.rule.conditions)).toEqual([
    'Şehir: Ankara hariç',
    'Sepete ekleme, son 30 gün: En az 1 kez',
    'Alışveriş, son 30 gün: Hiç yok',
    'Yaş: 18-25 arası',
    'Cinsiyet: Kadın',
  ])
})

test('şehir listesi: seçilenler "veya", hariç tutulanlar "ve" ile bağlanır', () => {
  const values = ['İstanbul', 'İzmir', 'Ankara']
  expect(filtered({ type: 'city', op: 'in', values })).toEqual(['Şehir: İstanbul, İzmir veya Ankara'])
  expect(filtered({ type: 'city', op: 'not_in', values })).toEqual(['Şehir: İstanbul, İzmir ve Ankara hariç'])
})

test('tek sınırlı yaş ve sıfırdan büyük üst sınır', () => {
  expect(filtered({ type: 'age', min: 18 }, { type: 'age', max: 25 })).toEqual(['Yaş: En az 18', 'Yaş: En fazla 25'])
  expect(filtered({ type: 'event', event: 'purchase', op: 'at_most', count: 2, within_days: 7 })).toEqual([
    'Alışveriş, son 7 gün: En fazla 2 kez',
  ])
})

test('koşulsuz kural herkes demektir, boş liste gibi görünmez', () => {
  expect(describeRule(replies.created_everyone.body.rule)).toEqual([{ name: 'Koşul', value: 'Yok, bütün kullanıcılar' }])
})

test('kaynak: mock, Claude modeli, elle düzenleme ve bilinmeyen', () => {
  expect(describeSource('mock', 'çıkardı')).toBe('Mock LLM çıkardı')
  expect(describeSource('claude-opus-5-6', 'yazdı')).toBe('claude-opus-5-6 yazdı')
  expect(describeSource('human', 'yazdı')).toBe('Elle düzenlendi')
  expect(describeSource('', 'çıkardı')).toBe('Kaynağı bilinmiyor')
})
