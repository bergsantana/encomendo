import { describe, expect, it } from 'vitest'

import { cepErrorWords, daysLine, isCep, normalizeCep } from './shipping'

describe('normalizeCep', () => {
  it.each([
    ['69050000', '69050000'],
    ['69050-000', '69050000'],
    [' 69.050-000 ', '69050000'],
    ['abc', ''],
  ])('keeps the digits of %s', (typed, digits) => {
    expect(normalizeCep(typed)).toBe(digits)
  })
})

describe('isCep', () => {
  it('takes exactly 8 digits, with or without the dash', () => {
    expect(isCep('69050-000')).toBe(true)
    expect(isCep('69050000')).toBe(true)
    expect(isCep('6905000')).toBe(false)
    expect(isCep('690500000')).toBe(false)
    expect(isCep('')).toBe(false)
    expect(cepErrorWords).toBe('Confira o CEP: use 8 dígitos.')
  })
})

describe('daysLine', () => {
  it.each([
    [0, 'Chega no dia em que é enviado'],
    [1, 'Chega em até 1 dia útil depois de enviado'],
    [2, 'Chega em até 2 dias úteis depois de enviado'],
    [15, 'Chega em até 15 dias úteis depois de enviado'],
  ])('words %i days', (days, words) => {
    expect(daysLine(days)).toBe(words)
  })
})
