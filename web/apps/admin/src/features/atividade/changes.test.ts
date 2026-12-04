import type { AuditChange } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { changeText, formatValue, labelText } from './changes'

const words = { assembly: 'Montagem' }

function change(overrides: Partial<AuditChange>): AuditChange {
  return { row: 'update', field: 'f', label: 'Campo', kind: 'text', ...overrides }
}

describe('a change line', () => {
  it('reads "{campo}: {de} → {para}" for an update', () => {
    expect(changeText(change({ label: 'Situação', from: 'A comprar', to: 'Comprado' }), words)).toBe('Situação: A comprar → Comprado')
  })

  it('shows only the new value on an insert and only the old one on a delete', () => {
    expect(changeText(change({ row: 'insert', label: 'Nome', to: 'Guidão' }), words)).toBe('Nome: Guidão')
    expect(changeText(change({ row: 'delete', label: 'Nome', from: 'Guidão' }), words)).toBe('Nome: Guidão')
  })

  it('says "vazio" for an absent or null value, either side', () => {
    expect(changeText(change({ label: 'Observação', from: null, to: 'Urgente' }), words)).toBe('Observação: vazio → Urgente')
    expect(changeText(change({ label: 'Observação', from: 'Urgente' }), words)).toBe('Observação: Urgente → vazio')
    expect(changeText(change({ label: 'Observação', from: '', to: null }), words)).toBe('Observação: vazio → vazio')
  })

  it('says whose it is for a change to a child of the subject', () => {
    expect(changeText(change({ part: 'Item Guidão', label: 'Situação', from: 'A comprar', to: 'Comprado' }), words)).toBe('Item Guidão: Situação: A comprar → Comprado')
    expect(changeText(change({ part: 'Pagamento de R$ 300,00 (Pix)', label: 'Anulado', kind: 'bool', from: false, to: true }), words)).toBe(
      'Pagamento de R$ 300,00 (Pix): Anulado: Não → Sim',
    )
  })

  it('puts the store\'s own word in a label that holds {Montagem}', () => {
    const days = change({ label: 'Dias de {Montagem}', kind: 'number', from: 3, to: 5 })

    expect(changeText(days, words)).toBe('Dias de Montagem: 3 → 5')
    expect(changeText(days, { assembly: 'Instalação' })).toBe('Dias de Instalação: 3 → 5')
    expect(labelText('{Montagem} e {Montagem}', 'Instalação')).toBe('Instalação e Instalação')
  })

  it('never reads a value as HTML', () => {
    expect(changeText(change({ label: 'Observação do cliente', to: '<b>oi</b>', row: 'insert' }), words)).toBe('Observação do cliente: <b>oi</b>')
  })
})

describe('a value by kind', () => {
  it('writes money from integer cents with the row\'s currency, BRL by default', () => {
    expect(formatValue({ kind: 'money', currency: 'BRL' }, 123456)).toBe('R$\u00a01.234,56')
    expect(formatValue({ kind: 'money' }, 30000)).toBe('R$\u00a0300,00')
    expect(formatValue({ kind: 'money', currency: 'USD' }, 5)).toBe('US$\u00a00,05')
    expect(formatValue({ kind: 'money' }, 0)).toBe('R$\u00a00,00')
  })

  it('writes yes or no as "Sim" or "Não"', () => {
    expect(formatValue({ kind: 'bool' }, true)).toBe('Sim')
    expect(formatValue({ kind: 'bool' }, false)).toBe('Não')
  })

  it('writes a date as dd/mm/aaaa without moving the day', () => {
    expect(formatValue({ kind: 'date' }, '2026-12-02')).toBe('02/12/2026')
    expect(formatValue({ kind: 'date' }, '2026-12-02T00:00:00Z')).toBe('02/12/2026')
  })

  it('writes a date and time in the store\'s time zone', () => {
    expect(formatValue({ kind: 'datetime' }, '2026-11-29T02:30:00Z', 'America/Sao_Paulo')).toBe('28/11/2026 23:30')
    expect(formatValue({ kind: 'datetime' }, 'not a date')).toBe('not a date')
  })

  it('writes a number with the pt-BR separators', () => {
    expect(formatValue({ kind: 'number' }, 1500)).toBe('1.500')
  })

  it('writes a percent from hundredths of a percent', () => {
    expect(formatValue({ kind: 'percent' }, 1250)).toBe('12,5%')
    expect(formatValue({ kind: 'percent' }, 1000)).toBe('10%')
    expect(formatValue({ kind: 'percent' }, 1234)).toBe('12,34%')
    expect(formatValue({ kind: 'percent' }, 5)).toBe('0,05%')
    expect(formatValue({ kind: 'percent' }, 0)).toBe('0%')
  })

  it('joins a list, and an empty one is "vazio"', () => {
    expect(formatValue({ kind: 'list' }, ['CB 500X', 'XRE 300'])).toBe('CB 500X, XRE 300')
    expect(formatValue({ kind: 'list' }, [])).toBe('vazio')
  })
})
