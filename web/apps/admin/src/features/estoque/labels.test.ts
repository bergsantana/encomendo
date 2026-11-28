import { describe, expect, it } from 'vitest'

import { choicesText, countDone, diffsText, movementName, reviewText, signedQuantity, stockName } from './labels'
import { camisetaG, camisetaM, caneca } from './testkit'

describe('stockName and choicesText', () => {
  it('writes the item with its choices, in the order the API sent them', () => {
    const two = { ...camisetaM, choices: [...camisetaM.choices, { optionId: 'o2', choiceId: 'c2', name: 'Cor', label: 'Azul' }] }
    expect(stockName(two)).toBe('Camiseta · Tamanho: M · Cor: Azul')
    expect(choicesText(two.choices)).toBe('Tamanho: M · Cor: Azul')
  })

  it('writes an item with no choices as its name alone', () => {
    expect(stockName(caneca)).toBe('Caneca branca')
    expect(choicesText(caneca.choices)).toBe('')
  })
})

describe('movementName', () => {
  it.each([
    [{ kind: 'entry' as const }, 'Entrada'],
    [{ kind: 'receipt' as const, ref: 'C-0012' }, 'Recebido (C-0012)'],
    [{ kind: 'adjustment' as const, reason: 'count' as const }, 'Ajuste: Contagem'],
    [{ kind: 'adjustment' as const, reason: 'loss' as const }, 'Ajuste: Perda'],
    [{ kind: 'adjustment' as const, reason: 'damage' as const }, 'Ajuste: Avaria'],
    [{ kind: 'adjustment' as const, reason: 'correction' as const }, 'Ajuste: Correção'],
    [{ kind: 'consumption' as const, ref: 'P-0231' }, 'Usado no pedido P-0231'],
    [{ kind: 'write_off' as const, ref: 'P-0231' }, 'Com defeito no pedido P-0231'],
  ])('names %j as %s', (movement, name) => {
    expect(movementName(movement)).toBe(name)
  })

  it('still names a movement whose reference or reason is missing', () => {
    expect(movementName({ kind: 'receipt' })).toBe('Recebido')
    expect(movementName({ kind: 'adjustment' })).toBe('Ajuste')
    expect(movementName({ kind: 'consumption' })).toBe('Usado no pedido')
    expect(movementName({ kind: 'write_off' })).toBe('Com defeito no pedido')
  })
})

describe('signedQuantity', () => {
  it('signs the quantity, with a real minus sign', () => {
    expect(signedQuantity(3)).toBe('+3')
    expect(signedQuantity(-1)).toBe('−1')
  })
})

describe('reviewText', () => {
  it('words the three reasons, the first as the design document does', () => {
    expect(reviewText({ stockItem: camisetaG, reason: 'options_changed' })).toBe(
      'Camiseta · Tamanho: G: as opções que separam o estoque mudaram. Ajuste esta contagem para zero e registre de novo nas variações certas.',
    )
    expect(reviewText({ stockItem: caneca, reason: 'archived' })).toContain('Caneca branca: este item foi arquivado')
    expect(reviewText({ stockItem: caneca, reason: 'not_stock_item' })).toContain('Caneca branca: este item não é mais de Estoque')
  })
})

describe('the count words', () => {
  it('says "1 diferença" and "3 diferenças"', () => {
    expect(diffsText(1)).toBe('1 diferença')
    expect(diffsText(3)).toBe('3 diferenças')
    expect(diffsText(0)).toBe('0 diferenças')
  })

  it('says "1 item ajustado" and "2 itens ajustados"', () => {
    expect(countDone(1)).toBe('Contagem salva: 1 item ajustado.')
    expect(countDone(2)).toBe('Contagem salva: 2 itens ajustados.')
  })
})
