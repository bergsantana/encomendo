import type { Order, Permission, ProductionJobState } from '@encomendo/api'
import { type VueWrapper, enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, link, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { orderAsAdmin } from '../../testing/orders'
import { newOrderState, type OrderState, serveOrder } from './testkit'
import { waitFor } from '../../testing/waits'

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const rights = {
  admin: ['order:read', 'order:write', 'order:manage'],
  staff: ['order:read', 'order:write'],
  viewer: ['order:read'],
} satisfies Record<string, Permission[]>
type Role = keyof typeof rights

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const first = orderAsAdmin().items[0] as Order['items'][number]
const itemId = first.id
const orderId = orderAsAdmin().id

/** orderWith is the order with one item, as the API sends it. */
function orderWith(overrides: Partial<Order['items'][number]>): OrderState {
  return newOrderState({ ...orderAsAdmin(), items: [{ ...first, ...overrides }] })
}

async function openOrder(state: OrderState, role: Role = 'admin', ...extra: Parameters<typeof server.use>) {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: role === 'admin' ? 'admin' : role === 'staff' ? 'staff' : 'viewer', permissions: rights[role] }))))
  serveOrder(server, state)
  server.use(...extra)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await flushPromises()
  return app
}

const situation = (wrapper: VueWrapper) => plain(wrapper.get('.items tbody td[data-label="Situação"]').text())
const actionsOf = (wrapper: VueWrapper) => wrapper.get('.items tbody td.enc-cards__actions')
const buttonsOf = (wrapper: VueWrapper) => actionsOf(wrapper).findAll('button').map((b) => b.text())

describe('an item reserved from stock', () => {
  const reserved = () => orderWith({ sourcingMode: 'stock', status: 'reserved', stockState: 'reserved', arrived: true, nextMoves: ['installed'] })

  it('reads "Reservado do estoque" and offers "Marcar como instalada" and, to Dono and Admin, "Com defeito"', async () => {
    const { wrapper } = await openOrder(reserved())

    expect(situation(wrapper)).toBe('Reservado do estoque')
    expect(buttonsOf(wrapper)).toEqual(['Com defeito', 'Marcar como instalada'])
  })

  it('leaves "Com defeito" to the roles that manage orders', async () => {
    const { wrapper } = await openOrder(reserved(), 'staff')

    expect(buttonsOf(wrapper)).toEqual(['Marcar como instalada'])
  })

  it('shows a Visualizador no action', async () => {
    const { wrapper } = await openOrder(reserved(), 'viewer')

    expect(buttonsOf(wrapper)).toEqual([])
  })

  it('offers "Com defeito" on a reserved item only, not on one still to buy or already installed', async () => {
    const toBuy = await openOrder(orderWith({ sourcingMode: 'stock', status: 'to_buy', stockState: 'out_of_stock' }))
    expect(buttonsOf(toBuy.wrapper)).not.toContain('Com defeito')
    toBuy.wrapper.unmount()

    const installed = await openOrder(orderWith({ sourcingMode: 'stock', status: 'installed', stockState: 'reserved', nextMoves: [] }))
    expect(buttonsOf(installed.wrapper)).not.toContain('Com defeito')
  })

  it('asks "O que houve?", and sends nothing without it', async () => {
    const state = reserved()
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Com defeito')
    expect(dialog.text()).toContain('O que houve?')
    expect(dialog.findAll('button').map((b) => b.text())).toEqual(['Registrar defeito', 'Voltar'])

    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(dialog.get('[role=alert]').text()).toBe('Conte o que houve com Banco de couro Scrambler.')
    expect(state.calls.defect).toBeUndefined()
  })

  it('records the defect with the note and the version, and says another unit was reserved', async () => {
    const state = reserved()
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    await wrapper.get('[role=dialog] textarea').setValue('  Veio rachada ')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(state.calls.defect?.map((call) => call.body)).toEqual([{ note: 'Veio rachada', version: 1 }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('Banco de couro Scrambler: uma unidade com defeito saiu do estoque. Outra foi reservada.')
  })

  it('says the item went to Compras when the stock had no other unit', async () => {
    const state = reserved()
    state.answers.defect = () => HttpResponse.json({ ...state.order, items: [{ ...first, sourcingMode: 'stock', status: 'to_buy', stockState: 'out_of_stock', nextMoves: [] }] })
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    await wrapper.get('[role=dialog] textarea').setValue('Veio rachada')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=status]').text()).toBe('Banco de couro Scrambler: uma unidade com defeito saiu do estoque. Sem estoque, o item foi para Compras.')
    expect(situation(wrapper)).toContain('Sem estoque')
  })

  it('closes the dialog when the item is no longer reserved, and offers "Recarregar" with the message', async () => {
    const state = reserved()
    state.answers.defect = () => problem(409, 'invalid_item_move', 'x')
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    await wrapper.get('[role=dialog] textarea').setValue('Veio rachada')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('.alert').text()).toContain('Este item não está mais reservado do estoque. Recarregue para ver a situação atual.')
    expect(button(wrapper.get('.alert'), 'Recarregar').exists()).toBe(true)
  })

  it('names the item when the API says the note is invalid', async () => {
    const state = reserved()
    state.answers.defect = () => problem(400, 'invalid', 'x')
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    await wrapper.get('[role=dialog] textarea').setValue('Veio rachada')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Conte o que houve com Banco de couro Scrambler.')
  })

  it('closes the dialog with "Voltar" and sends nothing', async () => {
    const state = reserved()
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Com defeito').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(state.calls.defect).toBeUndefined()
  })
})

describe('a stock item the stock could not give', () => {
  it('keeps the bought names and adds "Sem estoque" with why, by icon-free word on a badge', async () => {
    const { wrapper } = await openOrder(orderWith({ sourcingMode: 'stock', status: 'sent_to_supplier', stockState: 'out_of_stock' }))

    expect(situation(wrapper)).toContain('Enviada ao fornecedor')
    expect(situation(wrapper)).toContain('Sem estoque')
    expect(situation(wrapper)).toContain('Não havia estoque quando o pedido foi liberado.')
  })

  it('shows no "Sem estoque" on an item that was reserved, or one bought to order', async () => {
    const reserved = await openOrder(orderWith({ sourcingMode: 'stock', status: 'reserved', stockState: 'reserved', nextMoves: ['installed'] }))
    expect(situation(reserved.wrapper)).not.toContain('Sem estoque')
    reserved.wrapper.unmount()

    const bought = await openOrder(orderWith({ status: 'to_buy' }))
    expect(situation(bought.wrapper)).not.toContain('Sem estoque')
  })
})

describe('an in-house item with Produção on', () => {
  const stage = { id: '0190f3c4-5e1a-7b2c-8d3e-000000009001', name: 'Corte' }
  const job = (overrides: Partial<ProductionJobState> = {}): ProductionJobState => ({ orderItemId: itemId, orderId, state: 'in_stage', stage, assignee: { id: '0190f3c4-5e1a-7b2c-8d3e-000000006002', name: 'Bruno Lima' }, version: 3, ...overrides })

  function inHouse(status: Order['items'][number]['status'], jobs: ProductionJobState[], nextMoves: Order['items'][number]['nextMoves'] = []): OrderState {
    const state = orderWith({ sourcingMode: 'in_house', status, nextMoves })
    state.production = true
    state.jobs = jobs
    return state
  }

  it('shows the stage the board put it in, with its responsável, and "Ver em Produção"', async () => {
    const { wrapper, router } = await openOrder(inHouse('in_production', [job()]))

    expect(situation(wrapper)).toContain('Corte')
    expect(situation(wrapper)).toContain('Responsável: Bruno Lima')
    expect(situation(wrapper)).not.toContain('Em produção')
    expect(buttonsOf(wrapper)).toEqual([])
    await link(actionsOf(wrapper), 'Ver em Produção').trigger('click')
    await flushPromises()
    await waitFor(() => expect(router.currentRoute.value.name).toBe('production'))
  })

  it.each([
    ['queued', undefined, 'Na fila'],
    ['done', undefined, 'Pronto'],
  ] as const)('reads %s as "%s"', async (state, stageOf, label) => {
    const { wrapper } = await openOrder(inHouse(state === 'done' ? 'ready' : 'planned', [job({ state, stage: stageOf, assignee: null })]))

    expect(situation(wrapper)).toBe(label)
  })

  it('offers "Marcar como instalado" once ready, and no other move button', async () => {
    const { wrapper } = await openOrder(inHouse('ready', [job({ state: 'done', stage: undefined })], ['installed']))

    expect(buttonsOf(wrapper)).toEqual(['Marcar como instalado'])
    expect(actionsOf(wrapper).findAll('a').map((a) => a.text())).toEqual(['Ver em Produção'])
  })

  it('shows the stage names of whichever list the store uses', async () => {
    const { wrapper } = await openOrder(inHouse('in_production', [job({ stage: { id: 'x', name: 'Secagem do verniz' } })]))

    expect(situation(wrapper)).toContain('Secagem do verniz')
  })

  it('goes back to the item\'s own word once it is installed', async () => {
    const { wrapper } = await openOrder(inHouse('installed', [job({ state: 'done', stage: undefined })]))

    expect(situation(wrapper)).toBe('Instalado')
    expect(actionsOf(wrapper).findAll('a')).toHaveLength(0)
  })

  it('says the board moves it when the API refuses a manual move', async () => {
    const state = inHouse('ready', [job({ state: 'done', stage: undefined })], ['installed'])
    state.answers.move = () => problem(409, 'item_moved_by_production', 'x')
    const { wrapper } = await openOrder(state)

    await button(actionsOf(wrapper), 'Marcar como instalado').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toContain('Este item é movido pela Produção. Use o quadro de Produção.')
  })

  it('shows the plain status, with no link and no call, while Produção is off', async () => {
    const state = orderWith({ sourcingMode: 'in_house', status: 'planned', nextMoves: ['in_production'] })
    let called = false
    const { wrapper } = await openOrder(state, 'admin', http.get('*/api/v1/admin/production/orders/:id/jobs', () => {
      called = true
      return HttpResponse.json({ jobs: [] })
    }))

    expect(situation(wrapper)).toBe('Planejado')
    expect(buttonsOf(wrapper)).toEqual(['Iniciar produção'])
    expect(wrapper.text()).not.toContain('Ver em Produção')
    expect(called).toBe(false)
  })

  it('still works when the board cannot be read', async () => {
    const state = inHouse('in_production', [])
    const { wrapper } = await openOrder(state, 'admin', http.get('*/api/v1/admin/production/orders/:id/jobs', () => new HttpResponse(null, { status: 500 })))

    expect(situation(wrapper)).toBe('Em produção')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})
