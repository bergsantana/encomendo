import { describe, expect, it } from 'vitest'

import { countWords, formatDays, formatMoney, formatSignedDifference, formatWeekdayDate, initials, safeUrl } from './format'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
// Intl puts a no-break space after "R$".
const plain = (text: string) => text.replaceAll(' ', ' ')

describe('formatMoney', () => {
  it('shows cents as pt-BR currency', () => {
    expect(plain(formatMoney(brl(123456)))).toBe('R$ 1.234,56')
    expect(plain(formatMoney(brl(5)))).toBe('R$ 0,05')
  })
})

describe('formatSignedDifference', () => {
  it('shows a rise, a fall and no change', () => {
    expect(plain(formatSignedDifference(brl(100000), brl(112000)))).toBe('+ R$ 120,00')
    expect(plain(formatSignedDifference(brl(100000), brl(96000)))).toBe('− R$ 40,00')
    expect(formatSignedDifference(brl(100000), brl(100000))).toBe('Mesmo preço')
  })
})

describe('formatWeekdayDate', () => {
  it('adds the weekday to the day without moving it by the viewer zone', () => {
    expect(formatWeekdayDate('2026-12-12')).toBe('sáb., 12/12/2026')
  })
})

describe('formatDays and countWords', () => {
  const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }

  it('uses the singular for one', () => {
    expect(formatDays(1)).toBe('1 dia')
    expect(formatDays(3)).toBe('3 dias')
  })

  it('counts with the store words, plural in lower case', () => {
    expect(countWords(1, words)).toBe('1 peça')
    expect(countWords(3, words)).toBe('3 peças')
    expect(countWords(2, { ...words, item: 'item', items: 'Itens' })).toBe('2 itens')
  })
})

describe('safeUrl', () => {
  it('keeps same-host paths and http(s) URLs', () => {
    expect(safeUrl('/api/v1/store/photos/1')).toBe('/api/v1/store/photos/1')
    expect(safeUrl('https://wa.me/5592991234567?text=Ol%C3%A1')).toBe('https://wa.me/5592991234567?text=Ol%C3%A1')
  })

  it.each(['javascript:alert(1)', 'data:text/html,x', '//evil.example/x', 'vbscript:x', ''])('refuses %s', (url) => {
    expect(safeUrl(url)).toBeUndefined()
  })

  it('refuses a missing URL', () => {
    expect(safeUrl(undefined)).toBeUndefined()
  })
})

describe('initials', () => {
  it('takes the first letters of the first two words', () => {
    expect(initials('alta rpm motos')).toBe('AR')
    expect(initials('  Loja  ')).toBe('L')
  })
})
