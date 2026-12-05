import type { Permission, ReceiptRequest, RestockLine, SupplierOrder, ToBuy, ToReceive, ToReceiveLine } from '@encomendo/api'
import { type DOMWrapper, enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { brl } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { couros, newReceiving, receiveLine, savedReceipt, serve, serveReceiving, supplierOrderAnswer, supplierOrderId, toBuyAnswer, toReceiveAnswer } from './testkit'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const buyer: Permission[] = ['order:read', 'catalog:read', 'catalog:write', 'purchase:write', 'receiving:write', 'settings:read']

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

const plain = (text: string) => text.replace(/\u00a0/g, ' ')

/** restock is a pending restock line of Couros Paulista, as "A comprar" lists it; the owner's carries the unit cost. */
function restock(n: number, overrides: Partial<RestockLine> = {}, owner = false): RestockLine {
  return {
    lineId: id(3000 + n),
    stockItemId: id(3100 + n),
    catalogItemId: id(3200 + n),
    name: 'Camiseta',
    quantity: 6,
    choices: [{ name: 'Tamanho', label: 'M' }],
    supplierId: couros.id,
    supplierName: couros.name,
    ...(owner ? { cost: brl(2500) } : {}),
    ...overrides,
  }
}

/** withRestock is "A comprar" with restock lines added to Couros Paulista, which keeps its two items. */
function withRestock(lines: RestockLine[], owner = false): ToBuy {
  const answer = toBuyAnswer(owner)
  const [first, ...rest] = answer.suppliers
  if (first === undefined) throw new Error('no supplier')
  return { ...answer, suppliers: [{ ...first, restockLines: lines }, ...rest] }
}

function card(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('article').find((article) => article.get('h2').text() === name)
  if (found === undefined) throw new Error(`no card for ${name}`)
  return found
}

type Scope = Pick<VueWrapper | DOMWrapper<Element>, 'findAll'>

/** lineOf finds a line of a card by what it says. */
function lineOf(wrapper: Scope, text: string) {
  const found = wrapper.findAll('li.line').find((li) => li.text().includes(text))
  if (found === undefined) throw new Error(`no line with ${text}`)
  return found
}

/** openCompras opens "A comprar"; `extra` handlers go before the fake API's, so a test can change one answer. */
async function openCompras(toBuy: ToBuy, ...extra: Parameters<typeof server.use>) {
  server.use(todayHandler(), ...extra, ...serve({ toBuy }).handlers)
  const app = await openApp('/compras')
  await waitFor(() => expect(app.wrapper.text()).toContain('Couros Paulista'))
  return app
}

beforeEach(() => {
  signedInAs('admin', buyer)
  vi.spyOn(window, 'open').mockReturnValue(null)
})

describe('restock lines in "A comprar"', () => {
  it('shows the badge "Estoque" in place of the order and its arrival limit, and counts the line', async () => {
    const { wrapper } = await openCompras(withRestock([restock(1)]))

    const supplier = card(wrapper, 'Couros Paulista')
    expect(supplier.text()).toContain('3 itens')
    const line = lineOf(supplier, 'Camiseta')
    expect(plain(line.text())).toContain('6× Camiseta')
    expect(line.text()).toContain('Tamanho: M')
    expect(line.text()).toContain('Estoque')
    expect(line.text()).not.toContain('Pedido')
    expect(line.text()).not.toContain('Precisa chegar até')
    expect(line.find('a').exists()).toBe(false)
    // An order's item still shows both.
    expect(lineOf(supplier, 'Banco de couro CB 500X').text()).toContain('Precisa chegar até')
  })

  it('shows the unit cost only when the API sent it, which is the owner\'s', async () => {
    signedInAs('owner', buyer)
    const owner = await openCompras(withRestock([restock(1, {}, true)], true))
    expect(plain(lineOf(card(owner.wrapper, 'Couros Paulista'), 'Camiseta').text())).toContain('Custo (por unidade) R$ 25,00')
    owner.wrapper.unmount()

    const admin = await openCompras(withRestock([restock(1)]))
    expect(lineOf(card(admin.wrapper, 'Couros Paulista'), 'Camiseta').text()).not.toContain('Custo')
  })

  it('lists a supplier that has only restock lines', async () => {
    const only: ToBuy = { suppliers: [{ supplierId: couros.id, supplierName: couros.name, items: [], restockLines: [restock(1)] }], truncated: false }
    const { wrapper } = await openCompras(only)

    expect(card(wrapper, 'Couros Paulista').text()).toContain('1 item')
    expect(wrapper.text()).not.toContain('Nada para comprar agora.')
  })

  it('asks "Remover 6× Camiseta de Compras?" and does nothing on "Voltar"', async () => {
    const removed: string[] = []
    server.use(http.delete('*/api/v1/admin/purchasing/restock-lines/:id', ({ params }) => {
      removed.push(String(params.id))
      return new HttpResponse(null, { status: 204 })
    }))
    const { wrapper } = await openCompras(withRestock([restock(1)]))

    await wrapper.get('button[aria-label="Remover 6× Camiseta"]').trigger('click')
    const dialog = wrapper.get('[role=dialog]')

    expect(plain(dialog.get('h2').text())).toBe('Remover 6× Camiseta de Compras?')
    expect(plain(dialog.text()).match(/Remover 6× Camiseta de Compras\?/g)).toHaveLength(1)
    expect(dialog.findAll('button').map((b) => b.text())).toEqual(['Remover', 'Voltar'])
    await button(dialog, 'Voltar').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(removed).toEqual([])
  })

  it('removes the line, says "Removido de Compras." and reads the list again', async () => {
    const removed: string[] = []
    let reads = 0
    const lines = [restock(1)]
    const { wrapper } = await openCompras(
      withRestock(lines),
      http.get('*/api/v1/admin/purchasing/to-buy', () => {
        reads += 1
        return HttpResponse.json(withRestock(lines))
      }),
      http.delete('*/api/v1/admin/purchasing/restock-lines/:id', ({ params }) => {
        removed.push(String(params.id))
        lines.length = 0
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const before = reads

    await wrapper.get('button[aria-label="Remover 6× Camiseta"]').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Remover').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    await flushPromises()

    expect(removed).toEqual([id(3001)])
    expect(wrapper.get('[role=status]').text()).toBe('Removido de Compras.')
    expect(reads).toBeGreaterThan(before)
    expect(wrapper.text()).not.toContain('Camiseta')
  })

  it('says the line was already sent or removed, with the list read again', async () => {
    server.use(http.delete('*/api/v1/admin/purchasing/restock-lines/:id', () => problem(409, 'line_closed', 'x')))
    const { wrapper } = await openCompras(withRestock([restock(1)]))

    await wrapper.get('button[aria-label="Remover 6× Camiseta"]').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Remover').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Esta linha já foi recebida ou cancelada. Recarregue para ver a situação atual.')
  })

  it('sends the checked restock lines with the checked items, and leaves out the one that was unchecked', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/purchasing/supplier-orders/preview', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json({ text: 'Mensagem' })
      }),
      http.post('*/api/v1/admin/purchasing/supplier-orders', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json({ supplierOrder: supplierOrderAnswer(), whatsappUrl: 'https://wa.me/5511987654321?text=x', text: 'Mensagem' }, { status: 201 })
      }),
    )
    const { wrapper } = await openCompras(withRestock([restock(1), restock(2, { name: 'Caneca', choices: [] })]))
    const supplier = card(wrapper, 'Couros Paulista')

    await lineOf(supplier, 'Caneca').get('input').setValue(false)
    await button(supplier, 'Enviar pelo WhatsApp').trigger('click')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toMatchObject({ supplierId: couros.id, restockLineIds: [id(3001)] })
    expect((bodies[0]?.orderItemIds as string[]).length).toBe(2)
  })

  it('keeps "restockLineIds" out of a send that has none, so an item-only send is as before', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/purchasing/supplier-orders', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json({ supplierOrder: supplierOrderAnswer(), whatsappUrl: 'https://wa.me/5511987654321?text=x', text: 'Mensagem' }, { status: 201 })
      }),
    )
    const { wrapper } = await openCompras(toBuyAnswer())

    await button(card(wrapper, 'Moto Peças'), 'Enviar pelo WhatsApp').trigger('click')
    await flushPromises()

    expect(Object.keys(bodies[0] ?? {}).sort()).toEqual(['orderItemIds', 'supplierId'])
  })

  it('sends a supplier\'s restock lines alone, with no item', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/purchasing/supplier-orders', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json({ supplierOrder: supplierOrderAnswer(), whatsappUrl: 'https://wa.me/5511987654321?text=x', text: 'Mensagem' }, { status: 201 })
      }),
    )
    const only: ToBuy = { suppliers: [{ supplierId: couros.id, supplierName: couros.name, items: [], restockLines: [restock(1)] }], truncated: false }
    const { wrapper } = await openCompras(only)

    await button(card(wrapper, 'Couros Paulista'), 'Enviar pelo WhatsApp').trigger('click')
    await flushPromises()

    expect(bodies).toEqual([{ supplierId: couros.id, orderItemIds: [], restockLineIds: [id(3001)] }])
  })

  it('asks for at least one box when only the restock line was there and it is unchecked', async () => {
    const only: ToBuy = { suppliers: [{ supplierId: couros.id, supplierName: couros.name, items: [], restockLines: [restock(1)] }], truncated: false }
    const { wrapper } = await openCompras(only)

    await lineOf(card(wrapper, 'Couros Paulista'), 'Camiseta').get('input').setValue(false)

    expect(card(wrapper, 'Couros Paulista').text()).toContain('Marque ao menos um item.')
    expect(button(card(wrapper, 'Couros Paulista'), 'Enviar pelo WhatsApp').attributes('disabled')).toBeDefined()
  })
})

describe('"Sem estoque" in "A comprar"', () => {
  function withShortItem(outOfStock: boolean): ToBuy {
    const answer = toBuyAnswer()
    const [first, ...rest] = answer.suppliers
    const [item, ...others] = first?.items ?? []
    if (first === undefined || item === undefined) throw new Error('no supplier')
    return { ...answer, suppliers: [{ ...first, items: [{ ...item, outOfStock }, ...others] }, ...rest] }
  }

  it('shows the badge next to the order of a stock item the stock could not give', async () => {
    const { wrapper } = await openCompras(withShortItem(true))

    const line = lineOf(card(wrapper, 'Couros Paulista'), 'Banco de couro CB 500X')
    expect(plain(line.text()).replace(/\s+/g, ' ')).toContain('Pedido P-0231 Sem estoque')
    expect(line.text()).toContain('Precisa chegar até')
    // The other items of the card are not marked.
    expect(lineOf(card(wrapper, 'Couros Paulista'), 'Capa de banco').text()).not.toContain('Sem estoque')
  })

  it('shows no badge when the stock was not short', async () => {
    const { wrapper } = await openCompras(withShortItem(false))

    expect(wrapper.text()).not.toContain('Sem estoque')
  })
})

describe('a pedido de compra with restock lines', () => {
  it('shows "Estoque" in the "Pedido" column, and no order or deadline for the line', async () => {
    const order = supplierOrderAnswer(false, {
      restockLines: [{ id: id(2001), stockItemId: id(3101), catalogItemId: id(3201), name: 'Camiseta', quantity: 6, choices: [{ name: 'Tamanho', label: 'M' }], status: 'sent', promisedDate: '2026-12-12', checkNote: '' }],
    })
    server.use(todayHandler(), ...serve({ order }).handlers)
    const { wrapper } = await openApp(`/compras/pedidos/${supplierOrderId}`)
    await waitFor(() => expect(wrapper.text()).toContain('C-0012'))

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    const stockRow = rows[2]
    expect(stockRow?.get('th').text()).toContain('Camiseta')
    expect(stockRow?.get('td[data-label="Pedido"]').text()).toBe('Estoque')
    expect(stockRow?.find('td[data-label="Pedido"] a').exists()).toBe(false)
    expect(stockRow?.get('td[data-label="Precisa chegar até"]').text()).toBe('—')
    expect(stockRow?.get('td[data-label="Previsto"]').text()).toBe('12/12/2026')
    expect(stockRow?.get('td[data-label="Situação"]').text()).toBe('Enviada ao fornecedor')
    // The items of orders keep their order number.
    expect(rows[0]?.get('td[data-label="Pedido"]').text()).toBe('P-0231')
  })

  /** stockLine is a restock line of Camiseta; `overrides` sets its status, cost and the like. */
  const stockLine = (overrides: Partial<NonNullable<SupplierOrder['restockLines']>[number]> = {}): NonNullable<SupplierOrder['restockLines']>[number] => ({
    id: id(2001),
    stockItemId: id(3101),
    catalogItemId: id(3201),
    name: 'Camiseta',
    quantity: 6,
    choices: [{ name: 'Tamanho', label: 'M' }],
    status: 'sent',
    promisedDate: null,
    checkNote: '',
    ...overrides,
  })

  /** openStockOnly opens a pedido de compra whose only line is a restock line. */
  async function openStockOnly(line: ReturnType<typeof stockLine>, role: 'owner' | 'admin' = 'admin') {
    signedInAs(role, buyer)
    const order = supplierOrderAnswer(role === 'owner', { lines: [], restockLines: [line] })
    server.use(todayHandler(), ...serve({ order }).handlers)
    const app = await openApp(`/compras/pedidos/${supplierOrderId}`)
    await waitFor(() => expect(app.wrapper.text()).toContain('C-0012'))
    return app
  }

  const buttonsOf = (wrapper: VueWrapper) => wrapper.findAll('button').map((b) => b.text())
  const linksOf = (wrapper: VueWrapper) => wrapper.findAll('a').map((a) => a.text())

  it('offers "Informar prazo", "Marcar como em trânsito" and "Receber itens" when the only open line is a restock line', async () => {
    const { wrapper } = await openStockOnly(stockLine())

    expect(buttonsOf(wrapper)).toEqual(expect.arrayContaining(['Informar prazo', 'Marcar como em trânsito']))
    expect(linksOf(wrapper)).toContain('Receber itens')
  })

  it('offers no "Marcar como em trânsito" once the restock line is in transit, but still the prazo and "Receber itens"', async () => {
    const { wrapper } = await openStockOnly(stockLine({ status: 'in_transit' }))

    expect(buttonsOf(wrapper)).toContain('Informar prazo')
    expect(buttonsOf(wrapper)).not.toContain('Marcar como em trânsito')
    expect(linksOf(wrapper)).toContain('Receber itens')
  })

  it('offers none of the three once the restock line was received', async () => {
    const { wrapper } = await openStockOnly(stockLine({ status: 'received' }))

    expect(buttonsOf(wrapper)).not.toContain('Informar prazo')
    expect(buttonsOf(wrapper)).not.toContain('Marcar como em trânsito')
    expect(linksOf(wrapper)).not.toContain('Receber itens')
  })

  it('saves the prazo of a pedido de compra made only of restock lines', async () => {
    const sent: unknown[] = []
    server.use(
      http.put(`*/api/v1/admin/purchasing/supplier-orders/${supplierOrderId}/promised-date`, async ({ request }) => {
        sent.push(await request.json())
        return HttpResponse.json(supplierOrderAnswer(false, { lines: [], restockLines: [stockLine({ promisedDate: '2026-12-03' })], promisedDate: '2026-12-03', version: 2 }))
      }),
    )
    const { wrapper } = await openStockOnly(stockLine())

    await button(wrapper, 'Informar prazo').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Data prometida pelo fornecedor').setValue('2026-12-03')
    await button(dialog, 'Salvar prazo').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1, date: '2026-12-03' }])
    expect(wrapper.get('.summary__promise .date').text()).toBe('03/12/2026')
  })

  it('lists a restock line beside the items of orders for a date of its own in "Informar prazo"', async () => {
    signedInAs('admin', buyer)
    const sent: unknown[] = []
    const order = supplierOrderAnswer(false, { restockLines: [stockLine()] })
    server.use(
      todayHandler(),
      ...serve({ order }).handlers,
      http.put(`*/api/v1/admin/purchasing/supplier-orders/${supplierOrderId}/promised-date`, async ({ request }) => {
        sent.push(await request.json())
        return HttpResponse.json({ ...order, version: 2 })
      }),
    )
    const { wrapper } = await openApp(`/compras/pedidos/${supplierOrderId}`)
    await waitFor(() => expect(wrapper.text()).toContain('C-0012'))

    await button(wrapper, 'Informar prazo').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Data prometida pelo fornecedor').setValue('2026-12-03')
    await field(dialog, '6× Camiseta (Estoque)').setValue('2026-12-08')
    await button(dialog, 'Salvar prazo').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1, date: '2026-12-03', lines: [{ lineId: id(2001), date: '2026-12-08' }] }])
  })

  it('lets the owner record the price paid for a restock line, and nobody else', async () => {
    const sent: unknown[] = []
    server.use(
      http.put(`*/api/v1/admin/purchasing/supplier-orders/${supplierOrderId}/paid-prices`, async ({ request }) => {
        sent.push(await request.json())
        return HttpResponse.json(supplierOrderAnswer(true, { lines: [], restockLines: [stockLine({ cost: brl(3500), paidCost: brl(3290) })], version: 2 }))
      }),
    )
    const owner = await openStockOnly(stockLine({ cost: brl(3500) }), 'owner')

    await button(owner.wrapper, 'Informar preço pago').trigger('click')
    const dialog = owner.wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('6× Camiseta')
    const input = dialog.get('input')
    expect((input.element as HTMLInputElement).value).toBe('35,00')
    await input.setValue('32,90')
    await button(dialog, 'Salvar preços').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1, prices: [{ lineId: id(2001), cents: 3290 }] }])
    closeApps()
    const admin = await openStockOnly(stockLine())
    expect(buttonsOf(admin.wrapper)).not.toContain('Informar preço pago')
  })

  it('shows no restock row when the order has none', async () => {
    server.use(todayHandler(), ...serve({ order: supplierOrderAnswer() }).handlers)
    const { wrapper } = await openApp(`/compras/pedidos/${supplierOrderId}`)
    await waitFor(() => expect(wrapper.text()).toContain('C-0012'))

    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
  })
})

/** restockReceive is a restock line to receive. */
function restockReceive(n: number, overrides: Partial<ToReceive['groups'][number]['lines'][number]> = {}) {
  return { lineId: id(2100 + n), stockItemId: id(3100 + n), name: 'Camiseta', quantity: 6, choices: [{ name: 'Tamanho', label: 'M' }], ...overrides }
}

function receiveWithStock(toReceive: ToReceive) {
  const state = newReceiving({ toReceive })
  server.use(todayHandler(), ...serveReceiving(state), ...serve().handlers)
  return state
}

async function openReceber() {
  const app = await openApp('/compras/receber')
  await waitFor(() => expect(app.wrapper.text()).toContain('C-0012 · Couros Paulista'))
  return app
}

function lineRow(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('li.line').find((li) => li.get('p').text().includes(name))
  if (found === undefined) throw new Error(`no line for ${name}`)
  return found
}

describe('restock lines in Receber itens', () => {
  function answer(): ToReceive {
    const base = toReceiveAnswer()
    const [first, ...rest] = base.groups
    if (first === undefined) throw new Error('no group')
    return { ...base, groups: [{ ...first, restockLines: [restockReceive(1)] }, ...rest], restockToBuy: [restockReceive(2, { name: 'Caneca', choices: [] })] }
  }

  it('labels them "Para o estoque", in their group and in the counter list, with no order', async () => {
    receiveWithStock(answer())
    const { wrapper } = await openReceber()

    const grouped = lineRow(wrapper, 'Camiseta')
    expect(grouped.text()).toContain('Para o estoque')
    expect(grouped.text()).not.toContain('Pedido')
    const counter = lineRow(wrapper, 'Caneca')
    expect(counter.text()).toContain('Para o estoque')
    // The group's lines come first, then the counter's.
    const sections = wrapper.findAll('section.group')
    expect(sections[0]?.text()).toContain('Camiseta')
    expect(sections.at(-1)?.get('h2').text()).toBe('Comprados sem pedido de compra')
    expect(sections.at(-1)?.text()).toContain('Caneca')
    expect(lineRow(wrapper, 'Capa de banco').text()).toContain('Pedido P-0232')
  })

  it('finds a restock line by its item name in the search', async () => {
    receiveWithStock(answer())
    const { wrapper } = await openReceber()

    await wrapper.get('input[type=text]').setValue('caneca')

    expect(wrapper.findAll('li.line')).toHaveLength(1)
    expect(wrapper.get('li.line').text()).toContain('Caneca')
  })

  it('receives one by its lineId, and says what went into the stock and what went back to Compras', async () => {
    const state = receiveWithStock(answer())
    state.receipt = savedReceipt({
      restockEntries: [
        { lineId: id(2101), stockItemId: id(3101), name: 'Camiseta', check: 'ok' },
        { lineId: id(2102), stockItemId: id(3102), name: 'Caneca', check: 'defective' },
      ],
      toStock: [{ stockItemId: id(3101), name: 'Camiseta', quantity: 6, kept: false }],
    })
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Camiseta'), 'Tudo certo').trigger('click')
    await button(lineRow(wrapper, 'Caneca'), 'Com defeito').trigger('click')
    await lineRow(wrapper, 'Caneca').get('textarea').setValue('Veio quebrada')
    await button(wrapper, 'Salvar recebimento').trigger('click')
    await flushPromises()

    expect((state.receipts[0]?.body as ReceiptRequest).entries).toEqual([
      { lineId: id(2101), check: 'ok' },
      { lineId: id(2102), check: 'defective', note: 'Veio quebrada' },
    ])
    const result = plain(wrapper.get('.result').text())
    expect(result).toContain('Recebimento salvo.')
    expect(result).toContain('6× Camiseta entrou no estoque.')
    expect(result).toContain('Caneca voltou para Compras.')
  })

  it('words each unit from its own `kept` flag, even for a restock line and a kept line of the same stock item', async () => {
    const state = receiveWithStock(answer())
    state.receipt = savedReceipt({
      restockEntries: [{ lineId: id(2101), stockItemId: id(3101), name: 'Camiseta', check: 'ok' }],
      toStock: [
        { stockItemId: id(3101), name: 'Camiseta', quantity: 6, kept: false },
        { stockItemId: id(3101), name: 'Camiseta', quantity: 2, kept: true },
      ],
    })
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Camiseta'), 'Tudo certo').trigger('click')
    await button(wrapper, 'Salvar recebimento').trigger('click')
    await flushPromises()

    const result = plain(wrapper.get('.result').text())
    expect(result).toContain('6× Camiseta entrou no estoque.')
    expect(result).toContain('2× Camiseta guardado no estoque.')
  })

  it('asks for the note of a defective restock line, like any line', async () => {
    const state = receiveWithStock(answer())
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Camiseta'), 'Com defeito').trigger('click')
    await button(wrapper, 'Salvar recebimento').trigger('click')
    await flushPromises()

    expect(lineRow(wrapper, 'Camiseta').text()).toContain('Conte o que houve com Camiseta.')
    expect(state.receipts).toEqual([])
  })
})

describe('"Guardar no estoque"', () => {
  function answer(): ToReceive {
    const base = toReceiveAnswer()
    const [first, ...rest] = base.groups
    if (first === undefined) throw new Error('no group')
    const noticeLine: ToReceiveLine = receiveLine(1, { notice: 'order_cancelled', keepInStockAllowed: true })
    const plainLine: ToReceiveLine = receiveLine(2, { name: 'Capa de banco', quantity: 1, choices: [], orderId: id(8002), orderNumber: 'P-0232', notice: 'item_removed', keepInStockAllowed: false })
    return { ...base, groups: [{ ...first, lines: [noticeLine, plainLine] }, ...rest] }
  }

  it('is offered beside "Tudo certo" only on a line the API allows it for', async () => {
    receiveWithStock(answer())
    const { wrapper } = await openReceber()

    expect(lineRow(wrapper, 'Banco de couro CB 500X').findAll('button').map((b) => b.text())).toEqual(['Tudo certo', 'Guardar no estoque', 'Com defeito'])
    expect(lineRow(wrapper, 'Capa de banco').findAll('button').map((b) => b.text())).toEqual(['Tudo certo', 'Com defeito'])
    expect(lineRow(wrapper, 'Pastilha de freio').findAll('button').map((b) => b.text())).toEqual(['Tudo certo', 'Com defeito'])
  })

  it('sends keepInStock with check ok, and says "{qtd}× {item} guardado no estoque."', async () => {
    const state = receiveWithStock(answer())
    state.receipt = savedReceipt({ toStock: [{ stockItemId: id(3301), name: 'Banco de couro CB 500X', quantity: 2, kept: true }] })
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Banco de couro CB 500X'), 'Guardar no estoque').trigger('click')
    expect(lineRow(wrapper, 'Banco de couro CB 500X').get('button[aria-label^="Guardar no estoque"]').attributes('aria-pressed')).toBe('true')
    expect(lineRow(wrapper, 'Banco de couro CB 500X').get('button[aria-label^="Tudo certo"]').attributes('aria-pressed')).toBe('false')
    await button(wrapper, 'Salvar recebimento').trigger('click')
    await flushPromises()

    expect((state.receipts[0]?.body as ReceiptRequest).entries).toEqual([{ lineId: id(6001), check: 'ok', keepInStock: true }])
    expect(plain(wrapper.get('.result').text())).toContain('2× Banco de couro CB 500X guardado no estoque.')
  })

  it('does not send keepInStock after the person goes back to "Tudo certo"', async () => {
    const state = receiveWithStock(answer())
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Banco de couro CB 500X'), 'Guardar no estoque').trigger('click')
    await button(lineRow(wrapper, 'Banco de couro CB 500X'), 'Tudo certo').trigger('click')
    await button(wrapper, 'Salvar recebimento').trigger('click')
    await flushPromises()

    expect((state.receipts[0]?.body as ReceiptRequest).entries).toEqual([{ lineId: id(6001), check: 'ok' }])
  })

  it('takes the check back when the same button is pressed twice', async () => {
    receiveWithStock(answer())
    const { wrapper } = await openReceber()

    await button(lineRow(wrapper, 'Banco de couro CB 500X'), 'Guardar no estoque').trigger('click')
    await button(lineRow(wrapper, 'Banco de couro CB 500X'), 'Guardar no estoque').trigger('click')

    expect(button(wrapper, 'Salvar recebimento').attributes('disabled')).toBeDefined()
  })
})
