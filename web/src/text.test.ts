import { expect, test } from 'vitest'
import { replies } from '../testdata'
import { countCharacters, fill, longest } from './text'

test('doldurulmuş metin ve uzunluğu, onayın yazdığı mesajla aynıdır', () => {
  const { fills } = replies
  // Örnekler zor durumları gerçekten içermeli, yoksa test boşuna geçer.
  expect(fills.some((f) => f.person.first_name === null && f.text.startsWith('Değerli müşterimiz'))).toBe(true)
  expect(fills.some((f) => f.text.includes('🎉') && f.text.length > f.length)).toBe(true)
  expect(fills.some((f) => f.template.includes('{{first_name}}') && f.template.includes('{{city}}'))).toBe(true)
  for (const { template, person, text, length } of fills) {
    expect(fill(template, person)).toBe(text)
    expect(countCharacters(text)).toBe(length)
  }
})

test('isimsiz alıcı cümle ortasında küçük harfle yazılır', () => {
  expect(fill('Merhaba {{first_name}}!', { first_name: null, city: 'İzmir' })).toBe('Merhaba değerli müşterimiz!')
})

test('isim "{{city}}" veya "$&" olsa bile olduğu gibi yazılır', () => {
  expect(fill('{{first_name}}, {{city}}', { first_name: '{{city}}', city: '$&' })).toBe('{{city}}, $&')
})

test('en uzun alıcı metne göre değişir', () => {
  const people = [
    { first_name: 'Muhammed Abdurrahman', city: 'Van' },
    { first_name: 'Can', city: 'Afyonkarahisar' },
  ]
  expect(longest('Merhaba {{first_name}}', people)).toEqual({ length: 28, person: people[0] })
  expect(longest('{{city}} mağazası', people)).toEqual({ length: 23, person: people[1] })
})

test('metinde değişken veya kitlede alıcı yoksa yazının kendisi sayılır', () => {
  const people = [{ first_name: 'Can', city: 'Van' }]
  expect(longest('%30 indirim 🎉', people)).toEqual({ length: 13, person: null })
  expect(longest('Merhaba {{first_name}}', [])).toEqual({ length: 22, person: null })
})
