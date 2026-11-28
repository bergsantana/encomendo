import { describe, expect, it } from 'vitest'

import { countedValue, countRequest, difference, differences, parseWhole, rowProblems } from './count'
import { camisetaG, camisetaM, caneca } from './testkit'

const items = [camisetaM, camisetaG, caneca]

describe('parseWhole', () => {
  it.each([
    ['0', 0],
    ['12', 12],
    [' 7 ', 7],
    ['1000000', 1_000_000],
  ])('reads %j as %d', (text, value) => {
    expect(parseWhole(text)).toBe(value)
  })

  it.each(['', ' ', '-1', '1,5', '1.5', 'dez', '1000001', '12345678', '1e3', '+3'])('rejects %j', (text) => {
    expect(parseWhole(text)).toBeNull()
  })
})

describe('countedValue', () => {
  it('is null for a row nobody typed in, and NaN for one typed wrongly', () => {
    expect(countedValue(undefined)).toBeNull()
    expect(countedValue('  ')).toBeNull()
    expect(countedValue('abc')).toBeNaN()
    expect(countedValue('4')).toBe(4)
  })
})

describe('difference and differences', () => {
  it('is counted less what the system has', () => {
    expect(difference(camisetaM, '12')).toBe(2)
    expect(difference(camisetaM, '4')).toBe(-6)
    expect(difference(camisetaM, '10')).toBe(0)
  })

  it('has none for a row that was not counted or is wrong', () => {
    expect(difference(camisetaM, undefined)).toBeNull()
    expect(difference(camisetaM, 'x')).toBeNull()
  })

  it('lists only the rows that differ', () => {
    const found = differences(items, { [camisetaM.id]: '12', [camisetaG.id]: '3', [caneca.id]: '19', ignored: '9' })
    expect(found.map(({ item, delta }) => [item.id, delta])).toEqual([
      [camisetaM.id, 2],
      [caneca.id, -1],
    ])
  })
})

describe('rowProblems', () => {
  it('flags a count below what is reserved and text that is not a number, and nothing else', () => {
    const problems = rowProblems(items, { [camisetaM.id]: '1', [camisetaG.id]: 'x', [caneca.id]: '0' })

    expect(problems[camisetaM.id]).toBe('Camiseta · Tamanho: M tem 2 reservado para pedidos. Confira a contagem.')
    expect(problems[camisetaG.id]).toBe('Use um número inteiro de 0 a 1000000.')
    // Nothing is reserved for the mug, so zero is a fine count.
    expect(problems[caneca.id]).toBeUndefined()
  })

  it('accepts exactly what is reserved', () => {
    expect(rowProblems(items, { [camisetaM.id]: '2' })).toEqual({})
  })
})

describe('countRequest', () => {
  it('sends every counted row, equal or not, with the version it was read at, and leaves out the empty ones', () => {
    const body = countRequest(items, { [camisetaM.id]: '10', [camisetaG.id]: '', [caneca.id]: '18' })

    expect(body).toEqual({
      lines: [
        { stockItemId: camisetaM.id, counted: 10, version: 3 },
        { stockItemId: caneca.id, counted: 18, version: 2 },
      ],
    })
  })

  it('leaves out a row typed wrongly', () => {
    expect(countRequest(items, { [camisetaM.id]: 'x' })).toEqual({ lines: [] })
  })
})
