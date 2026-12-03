import { afterEach, describe, expect, it, vi } from 'vitest'

import { countWords, formatDays, formatInstantDate, formatInstantTime, formatMoney, formatSignedDifference, formatWeekdayDate, initials, safeExternalUrl, safeMailbox, safeUrl, safeWhatsappUrl } from './format'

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

/** servedOver makes the page look as if it was loaded over the given protocol. */
function servedOver(protocol: 'http:' | 'https:' | undefined) {
  vi.stubGlobal('window', protocol === undefined ? undefined : { location: { protocol } })
}

afterEach(() => {
  vi.unstubAllGlobals()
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
    servedOver('https:')
    expect(safeUrl(url)).toBeUndefined()
  })

  it('refuses a missing URL', () => {
    expect(safeUrl(undefined)).toBeUndefined()
  })

  describe('an absolute http URL, as the dev object store signs it', () => {
    const photo = 'http://localhost:9000/encomendo/t/1/items/2/3?X-Amz-Signature=abc'

    it('is kept when the page itself is served over http', () => {
      servedOver('http:')
      expect(safeUrl(photo)).toBe(photo)
    })

    it('is refused when the page is served over https', () => {
      servedOver('https:')
      expect(safeUrl(photo)).toBeUndefined()
    })

    it('is refused outside a browser page', () => {
      servedOver(undefined)
      expect(safeUrl(photo)).toBeUndefined()
    })

    it('still refuses every other scheme and unsafe character on an http page', () => {
      servedOver('http:')
      for (const url of ['javascript:alert(1)', 'data:text/html,x', 'ftp://example.com/x', '//evil.example/x', 'http://x.test/\\a', 'http://x.test/\n']) {
        expect(safeUrl(url), url).toBeUndefined()
      }
    })
  })
})

describe('the other URL guards on an http page', () => {
  it('stay https-only', () => {
    servedOver('http:')
    expect(safeWhatsappUrl('http://wa.me/5592991234567')).toBeUndefined()
    expect(safeExternalUrl('http://example.com/x')).toBeUndefined()
    expect(safeExternalUrl('https://example.com/x')).toBe('https://example.com/x')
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

describe('safeMailbox', () => {
  it('keeps an ordinary address, trimmed', () => {
    expect(safeMailbox('  oi@alta.com.br ')).toBe('oi@alta.com.br')
    expect(safeMailbox('a.b+c@sub.alta.com.br')).toBe('a.b+c@sub.alta.com.br')
  })

  it.each(['', undefined, 'oi', '@alta.com.br', 'oi@alta', 'oi@@alta.com', 'a@b@c.com', `${'a'.repeat(120)}@b.com`])('drops %j', (value) => {
    expect(safeMailbox(value)).toBeUndefined()
  })

  it.each(['?', '&', '%', '/', '#', ',', ';', '<', '>', '"', '\\', ' ', '\t', '\u0007', '\u00a0'])('refuses the character %j anywhere in the address, as the server does', (char) => {
    expect(safeMailbox(`a${char}b@alta.com`)).toBeUndefined()
    expect(safeMailbox(`ab@alta${char}.com`)).toBeUndefined()
  })
})

describe('formatInstantDate and formatInstantTime', () => {
  it('show the day and the hour of an instant, and nothing for a value that is no date', () => {
    expect(formatInstantDate('2026-12-05T15:00:00Z')).toMatch(/^\p{L}+\.?, 0[45]\/12\/2026$/u)
    expect(formatInstantTime('2026-12-05T15:30:00Z')).toMatch(/^\d{2}:30$/)
    expect(formatInstantDate('amanhã')).toBe('')
    expect(formatInstantTime('')).toBe('')
  })
})
