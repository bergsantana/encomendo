import type { HistoryEntry } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { historyText } from './historyText'
import { itemStatusLabel, itemTone } from './labels'

const at = '2026-11-28T12:00:00Z'
const ana = { id: '01936d1e-8b5a-7c2e-9f3a-000000000001', name: 'Ana' }

describe('the milestone 6 history entries (ADR 0032)', () => {
  it.each<[string, HistoryEntry, string]>([
    ['a reservation', { kind: 'stock_reserved', at, by: null, itemName: 'Dobradiça' }, 'O sistema reservou Dobradiça do estoque'],
    ['no stock', { kind: 'out_of_stock', at, by: null, itemName: 'Dobradiça' }, 'O sistema não achou estoque para Dobradiça'],
    ['a defect from stock', { kind: 'stock_defect', at, by: ana, itemName: 'Dobradiça', reason: 'Veio torta' }, 'Ana registrou defeito em Dobradiça do estoque: Veio torta'],
    ['a stage move', { kind: 'production_stage', at, by: ana, itemName: 'Armário', stage: 'Pintura' }, 'Ana moveu Armário para Pintura'],
    ['an at-risk alert', { kind: 'alert', at, by: null, itemName: 'Armário', alert: 'at_risk' }, 'O sistema marcou Armário como Pode atrasar'],
    ['a late alert', { kind: 'alert', at, by: null, itemName: 'Armário', alert: 'late' }, 'O sistema marcou Armário como Atrasada'],
    ['a defect from stock with no note', { kind: 'stock_defect', at, by: ana, itemName: 'Dobradiça' }, 'Ana registrou defeito em Dobradiça do estoque'],
  ])('words %s', (_, entry, text) => {
    expect(historyText(entry, [])).toBe(text)
  })
})

describe('an item reserved from stock', () => {
  it('reads "Reservado do estoque" with the arrived colour', () => {
    expect(itemStatusLabel('reserved', 'stock')).toBe('Reservado do estoque')
    expect(itemTone('reserved')).toBe('ready')
  })
})
