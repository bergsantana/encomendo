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

describe('the milestone 7 history entries (ADR 0033)', () => {
  it.each<[string, HistoryEntry, string]>([
    ['a store page order', { kind: 'created', at, by: null, origin: 'store' }, 'Pedido feito pela página da loja'],
    ['an authorless order from before milestone 7', { kind: 'created', at, by: null }, 'O sistema criou o pedido'],
    ['an order made by staff', { kind: 'created', at, by: ana }, 'Ana criou o pedido'],
    ['a claim by the client', { kind: 'client_linked', at, by: null }, 'O cliente adicionou o pedido à conta dele'],
    ['an unlink', { kind: 'client_unlinked', at, by: ana }, 'Ana desvinculou o pedido da conta do cliente'],
    ['the client deleting their account', { kind: 'client_deleted', at, by: null }, 'O cliente excluiu a conta'],
    ['a move the sinal made', { kind: 'status', at, by: null, to: { key: 'confirmado', label: 'Confirmado', clientLabel: 'Confirmado', phase: 'confirmed' } }, 'O sistema moveu para Confirmado'],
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

describe('the board and stock moves of an item (ADR 0032)', () => {
  const stockId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a1'
  const houseId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a2'
  const items = [
    { id: stockId, sourcingMode: 'stock' },
    { id: houseId, sourcingMode: 'in_house' },
  ] as unknown as Parameters<typeof historyText>[1]

  it.each<[string, HistoryEntry, string]>([
    ['a stock item installed', { kind: 'item', at, by: ana, itemId: stockId, itemName: 'Dobradiça', itemFrom: 'reserved', itemTo: 'installed' }, 'Ana marcou Dobradiça como instalada (estoque)'],
    ['a start on the board', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'planned', itemTo: 'in_production', stage: 'Corte' }, 'Ana iniciou a produção de Armário'],
    ['a job made ready', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'in_production', itemTo: 'ready', stage: 'Pintura', check: 'ok' }, 'Ana marcou Armário como pronto'],
    ['a defect at the last stage', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'in_production', itemTo: 'in_production', stage: 'Corte', check: 'defective', reason: 'Rachou' }, 'Ana marcou Armário com defeito: Rachou'],
    ['a defect with no note', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'in_production', itemTo: 'in_production', stage: 'Corte', check: 'defective' }, 'Ana marcou Armário com defeito'],
    ['a move back to a stage', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'ready', itemTo: 'in_production', stage: 'Pintura' }, 'Ana voltou Armário para Pintura'],
    ['a move back to the queue', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'in_production', itemTo: 'planned' }, 'Ana voltou Armário para Na fila'],
    ['a move to planned that did not come from production, with no stage', { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'ready', itemTo: 'planned' }, 'Ana marcou Armário como planejado'],
  ])('words %s', (_, entry, text) => {
    expect(historyText(entry, items)).toBe(text)
  })

  it('keeps the plain wording of an in-house move the order screen made with Produção off', () => {
    const entry: HistoryEntry = { kind: 'item', at, by: ana, itemId: houseId, itemName: 'Armário', itemFrom: 'planned', itemTo: 'in_production' }
    expect(historyText(entry, items)).toBe('Ana marcou Armário como em produção')
  })

  it('keeps the plain wording of a bought item installed', () => {
    const entry: HistoryEntry = { kind: 'item', at, by: ana, itemId: 'other', itemName: 'Banco', itemFrom: 'received', itemTo: 'installed' }
    expect(historyText(entry, items)).toBe('Ana marcou Banco como instalada')
  })
})

describe('the milestone 10 history entries (ADR 0039)', () => {
  const money = (cents: number) => ({ cents, currency: 'BRL' })
  const entry = (partial: Partial<HistoryEntry> & Pick<HistoryEntry, 'kind'>): HistoryEntry => ({ at, by: null, ...partial })

  it.each<[string, HistoryEntry, string]>([
    ['an order released with no sinal due', entry({ kind: 'released_no_deposit' }), 'Pedido sem sinal: liberado pelo sistema'],
    ['a refund Asaas confirmed', entry({ kind: 'payment_refunded', amount: money(5000), online: true }), 'O sistema registrou a devolução de R$ 50,00 (Asaas)'],
    ['a Pix paid through Asaas', entry({ kind: 'payment', online: true, paymentKind: 'deposit', paymentMethod: 'pix', amount: money(30000) }), 'O sistema registrou o sinal de R$ 300,00 (Pix, Asaas)'],
    ['a card in installments', entry({ kind: 'payment', online: true, installments: 3, paymentKind: 'balance', paymentMethod: 'cartao_credito', amount: money(70000) }), 'O sistema registrou o saldo de R$ 700,00 (Cartão de crédito, Asaas, 3x)'],
    ['a card in one payment', entry({ kind: 'payment', online: true, installments: 1, paymentKind: 'balance', paymentMethod: 'cartao_credito', amount: money(70000) }), 'O sistema registrou o saldo de R$ 700,00 (Cartão de crédito, Asaas)'],
    ['a payment recorded by hand', entry({ kind: 'payment', by: ana, online: false, paymentKind: 'deposit', paymentMethod: 'pix', amount: money(30000) }), 'Ana registrou o sinal de R$ 300,00 (Pix)'],
    ['a payment recorded by hand before the flag existed', entry({ kind: 'payment', by: ana, paymentKind: 'deposit', paymentMethod: 'pix', amount: money(30000) }), 'Ana registrou o sinal de R$ 300,00 (Pix)'],
    ['a payment voided by the refund', entry({ kind: 'payment_voided', online: true, amount: money(30000), reason: 'Devolvido pelo Asaas' }), 'O sistema anulou o pagamento de R$ 300,00: Devolvido pelo Asaas'],
  ])('words %s', (_, value, text) => {
    expect(historyText(value, []).replaceAll('\u00a0', ' ')).toBe(text)
  })
})

describe('the milestone 11 history entries (ADR 0038)', () => {
  const status = (label: string, phase: 'shipped' | 'handed_over') => ({ key: 'x', label, clientLabel: label, phase })
  it.each<[string, HistoryEntry, string]>([
    ['a typed code', { kind: 'tracking_code', at, by: ana, carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR' }, 'Ana informou o código de rastreio AA123456789BR (Correios)'],
    ['a typed code of another carrier', { kind: 'tracking_code', at, by: ana, carrier: 'other', carrierName: 'Transportadora Sul', trackingCode: 'TS-77' }, 'Ana informou o código de rastreio TS-77 (Transportadora Sul)'],
    ['the move the system made on a post', { kind: 'status', at, by: null, to: status('Enviado', 'shipped'), carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR' }, 'O sistema moveu para Enviado: postado pela transportadora (Correios AA123456789BR)'],
    ['the same move in another workflow', { kind: 'status', at, by: null, to: status('A caminho', 'shipped'), carrier: 'jadlog', carrierName: 'Jadlog', trackingCode: 'JD1' }, 'O sistema moveu para A caminho: postado pela transportadora (Jadlog JD1)'],
    ['a post the order could not follow', { kind: 'carrier_posted', at, by: null, carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR' }, 'Postado pela transportadora (Correios AA123456789BR), mas o pedido ainda está em Em montagem'],
    ['a plain move by a person', { kind: 'status', at, by: ana, to: status('Entregue', 'handed_over') }, 'Ana moveu para Entregue'],
  ])('words %s', (_, entry, text) => {
    expect(historyText(entry, [], 'Em montagem')).toBe(text)
  })
})

describe('the "Enviado" history entries (ADR 0041)', () => {
  const status = (label: string, phase: 'shipped' | 'handed_over') => ({ key: 'x', label, clientLabel: label, phase })
  it.each<[string, HistoryEntry, string]>([
    ['the system moving into shipped on a post', { kind: 'status', at, by: null, to: status('Enviado', 'shipped'), carrier: 'correios', carrierEvent: 'posted' }, 'O sistema moveu para Enviado: postado pela transportadora'],
    ['the same in another workflow', { kind: 'status', at, by: null, to: status('A caminho', 'shipped'), carrier: 'jadlog', carrierEvent: 'posted' }, 'O sistema moveu para A caminho: postado pela transportadora'],
    ['the system moving into handed over on a delivery', { kind: 'status', at, by: null, to: status('Entregue', 'handed_over'), carrier: 'correios', carrierEvent: 'delivered' }, 'O sistema moveu para Entregue: entregue pela transportadora'],
    ['the same in another workflow', { kind: 'status', at, by: null, to: status('Retirado', 'handed_over'), carrier: 'jadlog', carrierEvent: 'delivered', carrierName: 'Jadlog', trackingCode: 'JD1' }, 'O sistema moveu para Retirado: entregue pela transportadora (Jadlog JD1)'],
    ['an older entry into handed over with a carrier and no carrierEvent', { kind: 'status', at, by: null, to: status('Entregue', 'handed_over'), carrier: 'correios' }, 'O sistema moveu para Entregue: postado pela transportadora'],
    ['a delivery the order could not follow', { kind: 'carrier_delivered', at, by: null }, 'Entregue pela transportadora, mas o pedido ainda está em Enviado'],
    ['a person typing the code into shipped', { kind: 'status', at, by: ana, to: status('Enviado', 'shipped') }, 'Ana moveu para Enviado'],
    ['a hand-over no delivered event confirmed', { kind: 'status', at, by: ana, to: status('Entregue', 'handed_over'), withoutTracking: true }, 'Ana marcou como entregue sem a confirmação do rastreio'],
    ['the same in another workflow', { kind: 'status', at, by: ana, to: status('Retirado', 'handed_over'), withoutTracking: true }, 'Ana marcou como entregue sem a confirmação do rastreio'],
  ])('words %s', (_, entry, text) => {
    expect(historyText(entry, [], 'Enviado')).toBe(text)
  })
})
