import { describe, expect, it } from 'vitest'

import { basisPointsToText, parseBasisPoints, parseFixedCents, postingFeeDraft, postingFeeField, toPostingFeeRequest } from './postingFeeForm'

// "Remuneração por postagem" as typed and as sent (ADR 0040): integers only,
// read from the digits, never from floats.

describe('parseBasisPoints', () => {
  it.each([
    ['', 0],
    ['0', 0],
    ['10', 1000],
    ['12,5', 1250],
    ['12.5', 1250],
    ['12,05', 1205],
    ['12,50 %', 1250],
    ['0,01', 1],
    ['100', 10000],
    ['100,00', 10000],
    [' 7 ', 700],
  ])('reads %j as %i', (text, want) => {
    expect(parseBasisPoints(text)).toBe(want)
  })

  it.each(['12,345', '100,01', '101', '-1', 'dez', '1.000', '10,', ',5', '1000'])('refuses %j', (text) => {
    expect(parseBasisPoints(text)).toBeNull()
  })
})

describe('basisPointsToText', () => {
  it.each([
    [0, ''],
    [1000, '10'],
    [1250, '12,5'],
    [1205, '12,05'],
    [1, '0,01'],
    [10000, '100'],
  ])('writes %i as %j, which reads back the same', (basisPoints, want) => {
    expect(basisPointsToText(basisPoints)).toBe(want)
    expect(parseBasisPoints(want)).toBe(basisPoints)
  })
})

describe('parseFixedCents', () => {
  it.each([
    ['', 0],
    ['2', 200],
    ['2,00', 200],
    ['R$ 2,5', 250],
    ['100,00', 10000],
  ])('reads %j as %i', (text, want) => {
    expect(parseFixedCents(text)).toBe(want)
  })

  it.each(['100,01', '1.000', 'dois', '-2'])('refuses %j', (text) => {
    expect(parseFixedCents(text)).toBeNull()
  })
})

describe('postingFeeDraft and postingFeeField', () => {
  it('leaves no fee blank and fills a saved one', () => {
    expect(postingFeeDraft(undefined)).toEqual({ percent: '', fixed: '' })
    expect(postingFeeDraft({ basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } })).toEqual({ percent: '', fixed: '' })
    expect(postingFeeDraft({ basisPoints: 1000, fixed: { cents: 200, currency: 'BRL' } })).toEqual({ percent: '10', fixed: '2,00' })
  })

  it("maps the API's fee fields to the form's and keeps any other name", () => {
    expect(postingFeeField('postingFee.basisPoints')).toBe('postingPercent')
    expect(postingFeeField('postingFee.fixedCents')).toBe('postingFixed')
    expect(postingFeeField('version')).toBe('version')
  })
})

describe('toPostingFeeRequest', () => {
  it('sends the fee as integers with the version, a blank field as zero', () => {
    expect(toPostingFeeRequest({ percent: '12,5', fixed: '2,00' }, 4)).toEqual({ postingFee: { basisPoints: 1250, fixedCents: 200 }, version: 4 })
    expect(toPostingFeeRequest({ percent: '', fixed: '' }, 1)).toEqual({ postingFee: { basisPoints: 0, fixedCents: 0 }, version: 1 })
  })

  it.each([
    ['a percent with three decimals', { percent: '12,345', fixed: '' }],
    ['a percent above 100', { percent: '101', fixed: '' }],
    ['a fixed amount above R$ 100,00', { percent: '', fixed: '100,01' }],
    ['words', { percent: 'dez', fixed: '' }],
  ])('refuses %s instead of sending zero', (_, draft) => {
    expect(() => toPostingFeeRequest(draft, 1)).toThrow()
  })
})
