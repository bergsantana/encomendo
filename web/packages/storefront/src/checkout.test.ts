import type { StoreQuote } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { checkoutKindWords, checkoutLabel, checkoutThing, minimumWords, missingToMinimum } from './checkout'
import { formatDeadline } from './format'

const money = (cents: number) => ({ cents, currency: 'BRL' })

function quote(itemCents: number[], overrides: Partial<StoreQuote> = {}): StoreQuote {
  return {
    lines: itemCents.map((cents) => ({ price: money(cents), items: [{ name: 'Adesivo', quantity: 1, unitPrice: money(cents), options: [], readyNow: false }] })),
    total: money(itemCents.reduce((sum, cents) => sum + cents, 0)),
    deposit: money(100),
    depositPercent: 50,
    noDepositDue: false,
    readyBy: '2026-12-12',
    freightToAgree: false,
    minimum: money(500),
    ...overrides,
  }
}

const plain = (text: string | null) => text?.replace(/\u00a0/g, ' ') ?? null

describe('minimumWords', () => {
  it('says the minimum and what is missing, from the lines as priced', () => {
    expect(plain(minimumWords(quote([300], { belowMinimum: true })))).toBe('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.')
    expect(plain(minimumWords(quote([100, 150], { belowMinimum: true })))).toBe('O pedido mínimo é R$ 5,00. Faltam R$ 2,50.')
  })

  it('never counts the frete: the total may reach the minimum and the items not', () => {
    expect(plain(minimumWords(quote([300], { belowMinimum: true, total: money(2300), freight: money(2000) })))).toBe('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.')
  })

  it('uses the server\'s missingToMinimum when it sends one, whatever the lines add up to', () => {
    expect(plain(minimumWords(quote([300], { belowMinimum: true, missingToMinimum: money(250) })))).toBe('O pedido mínimo é R$ 5,00. Faltam R$ 2,50.')
  })

  it('says nothing while the server says the cart reaches it, or sent no minimum', () => {
    expect(minimumWords(quote([800]))).toBeNull()
    expect(minimumWords(quote([300], { minimum: undefined, belowMinimum: true }))).toBeNull()
    expect(minimumWords(null)).toBeNull()
  })

  it('never shows a negative missing amount', () => {
    expect(missingToMinimum(quote([300], { belowMinimum: true }))).toEqual(money(200))
    expect(missingToMinimum(quote([900], { belowMinimum: true }))).toEqual(money(0))
    expect(missingToMinimum(quote([900]))).toBeNull()
  })
})

describe('what "Pagar agora" is', () => {
  it('names the sinal with its percent, a raised sinal, and the whole order', () => {
    const current = quote([8000], { deposit: money(4000), depositPercent: 50 })
    expect(checkoutKindWords(current, { kind: 'deposit', amount: money(4000) })).toBe('Sinal (50%)')
    expect(checkoutKindWords(quote([8000], { deposit: money(200), depositPercent: 5 }), { kind: 'deposit', amount: money(500) })).toBe('Sinal mínimo')
    expect(checkoutKindWords(current, { kind: 'balance', amount: money(8000) })).toBe('Pedido todo, com o frete')
  })

  it('reads "Sinal mínimo" from the server\'s raised flag, and not from amounts when the flag says otherwise', () => {
    const current = quote([8000], { deposit: money(200), depositPercent: 5 })
    expect(checkoutKindWords(current, { kind: 'deposit', amount: money(500), raised: true })).toBe('Sinal mínimo')
    expect(checkoutKindWords(current, { kind: 'deposit', amount: money(500), raised: false })).toBe('Sinal (5%)')
  })

  it('names the whole order when the server says the sinal takes it all (ADR 0048 choice D)', () => {
    // R$ 8,00 at 50%: the sinal of R$ 4,00 would leave R$ 4,00, under the online minimum.
    const eight = quote([800], { deposit: money(400), depositPercent: 50 })
    const due = { kind: 'deposit' as const, amount: money(800), wholeOrder: true }
    expect(checkoutKindWords(eight, due)).toBe('Pedido todo, com o frete')
    expect(checkoutThing(due.kind, due.wholeOrder)).toBe('o pedido')
  })

  it('words the thing asked in a sentence and as a caption', () => {
    expect(checkoutThing('deposit')).toBe('o sinal')
    expect(checkoutThing('balance')).toBe('o pedido')
    expect(checkoutLabel('deposit')).toBe('Sinal')
    expect(checkoutLabel('balance')).toBe('Total do pedido')
  })

  it('captions a sinal that is the whole order "Total do pedido", never "Sinal" (ADR 0048 choice D)', () => {
    expect(checkoutLabel('deposit', true)).toBe('Total do pedido')
    expect(checkoutLabel('deposit', false)).toBe('Sinal')
  })
})

describe('formatDeadline', () => {
  it('is the weekday and the hour, and nothing for what is no date', () => {
    expect(formatDeadline('not a date')).toBe('')
    expect(formatDeadline('2026-12-06T18:30:00Z')).toMatch(/^\p{L}+(-feira)?, \d{2}:\d{2}$/u)
  })
})
