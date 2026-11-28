import { describe, expect, it } from 'vitest'

import { countWords, formatDays, formatMoney, formatSignedDifference, formatWeekdayDate, initials, safeUrl, safeWhatsappUrl } from './format'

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
  it('keeps same-host paths and https URLs', () => {
    expect(safeUrl('/api/v1/store/photos/1')).toBe('/api/v1/store/photos/1')
    expect(safeUrl('https://wa.me/5592991234567?text=Ol%C3%A1')).toBe('https://wa.me/5592991234567?text=Ol%C3%A1')
  })

  it.each([
    ['a script', 'javascript:alert(1)'],
    ['a data URL', 'data:text/html,x'],
    ['a protocol-relative URL', '//evil.example/x'],
    ['a backslash path', '/\\evil.example/x'],
    ['a tab inside the slashes', '/\t/evil.example/x'],
    ['a newline inside the slashes', '/\n/evil.example/x'],
    ['a backslash after the slash', '/\\/evil.example'],
    ['plain http', 'http://example.com/x'],
    ['another scheme', 'ftp://example.com/x'],
    ['a relative path', 'photos/1'],
    ['an empty URL', ''],
  ])('refuses %s', (_name, url) => {
    expect(safeUrl(url)).toBeUndefined()
  })

  it('refuses a missing URL', () => {
    expect(safeUrl(undefined)).toBeUndefined()
  })
})

describe('safeWhatsappUrl', () => {
  it('keeps an https wa.me link', () => {
    expect(safeWhatsappUrl('https://wa.me/5592991234567?text=Ol%C3%A1')).toBe('https://wa.me/5592991234567?text=Ol%C3%A1')
  })

  it.each([
    ['another host', 'https://evil.example/5592991234567'],
    ['a host that only contains wa.me', 'https://wa.me.evil.example/x'],
    ['credentials in front of wa.me', 'https://wa.me@evil.example/x'],
    ['a port', 'https://wa.me:8443/x'],
    ['plain http', 'http://wa.me/5592991234567'],
    ['a script', 'javascript:alert(1)'],
    ['a same-host path', '/api/v1/store/photos/1'],
    ['a backslash', 'https://wa.me\\@evil.example/x'],
  ])('refuses %s', (_name, url) => {
    expect(safeWhatsappUrl(url)).toBeUndefined()
  })

  it('refuses a missing link', () => {
    expect(safeWhatsappUrl(undefined)).toBeUndefined()
  })
})

describe('initials', () => {
  it('takes the first letters of the first two words', () => {
    expect(initials('alta rpm motos')).toBe('AR')
    expect(initials('  Loja  ')).toBe('L')
  })
})
