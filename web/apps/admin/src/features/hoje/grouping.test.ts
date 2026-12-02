import { describe, expect, it } from 'vitest'

import { encomendaMontagem, orderSummary } from '../../testing/orders'
import { groupAlertNeeds, type Need } from './grouping'

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const first = orderSummary(encomendaMontagem, 'comprando', { id: id(1), number: 'P-0001' })
const second = orderSummary(encomendaMontagem, 'comprando', { id: id(2), number: 'P-0002' })

const late = (order: Need['order'], itemName: string): Need => ({ kind: 'late', order, itemName })
const atRisk = (order: Need['order'], itemName: string): Need => ({ kind: 'at_risk', order, itemName })

describe('groupAlertNeeds', () => {
  it('keeps one entry as it is, counted once', () => {
    const rows = groupAlertNeeds([late(first, 'Banco')])

    expect(rows).toEqual([{ kind: 'late', order: first, itemName: 'Banco', count: 1 }])
  })

  it('merges the late items of one order into one row at the first one, counting them', () => {
    const rows = groupAlertNeeds([late(first, 'Banco'), atRisk(second, 'Escapamento'), late(first, 'Guidão'), late(first, 'Manete')])

    expect(rows.map((row) => [row.kind, row.order.number, row.count])).toEqual([
      ['late', 'P-0001', 3],
      ['at_risk', 'P-0002', 1],
    ])
  })

  it('merges the at-risk items of one order, apart from its late ones', () => {
    const rows = groupAlertNeeds([atRisk(first, 'Banco'), late(first, 'Guidão'), atRisk(first, 'Manete')])

    expect(rows.map((row) => [row.kind, row.count])).toEqual([
      ['at_risk', 2],
      ['late', 1],
    ])
  })

  it('never merges two orders', () => {
    const rows = groupAlertNeeds([late(first, 'Banco'), late(second, 'Banco')])

    expect(rows.map((row) => [row.order.number, row.count])).toEqual([
      ['P-0001', 1],
      ['P-0002', 1],
    ])
  })

  it('passes the other kinds through, even when an order has several', () => {
    const needs: Need[] = [
      { kind: 'awaiting_deposit', order: first, days: 4 },
      { kind: 'awaiting_deposit', order: first, days: 4 },
      { kind: 'store_order', order: first },
      { kind: 'store_order', order: first },
    ]

    expect(groupAlertNeeds(needs)).toHaveLength(4)
  })

  it('does not change what it was given', () => {
    const needs = [late(first, 'Banco'), late(first, 'Guidão')]

    groupAlertNeeds(needs)

    expect(needs).toEqual([late(first, 'Banco'), late(first, 'Guidão')])
  })

  it('returns nothing for nothing', () => {
    expect(groupAlertNeeds([])).toEqual([])
  })
})
