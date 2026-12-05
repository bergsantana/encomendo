import type { Order, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { brl, correiosRef, encomendaEnviado, orderAsAdmin, orderProblem, prontaEntregaEnviado, sedexChoice, shipmentOf, shipmentsOf, statusOf } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { newOrderState, type OrderState, serveOrder } from './testkit'

// "Enviado" (ADR 0041) on the order screen: the one next step, the hint in
// "Envio", the guard messages, and a typed code that moves the order. Two
// workflows with other words for the same phases, so nothing depends on a label.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const manage: Permission[] = ['order:read', 'order:write', 'order:manage', 'shipping:buy']
const staff: Permission[] = ['order:read', 'order:write']
const plain = (text: string) => text.replaceAll('\u00a0', ' ')

/** Each case names the statuses by phase: where the order waits, the Enviado of the store, and the handed-over one. */
const cases = [
  { workflow: encomendaEnviado, ready: 'pronto', shipped: 'enviado', shippedLabel: 'Enviado', handedLabel: 'Entregue', handedKey: 'entregue' },
  { workflow: prontaEntregaEnviado, ready: 'separado', shipped: 'a_caminho', shippedLabel: 'A caminho', handedLabel: 'Retirado', handedKey: 'retirado' },
] as const
type Case = (typeof cases)[number]

/** carrierOrder is a delivery order with a Melhor Envio frete, in `status`, with the moves the API leaves it. */
function carrierOrder(c: Case, status: string, moves: readonly string[], overrides: Partial<Order> = {}): OrderState {
  return newOrderState(
    orderAsAdmin(c.workflow, status, {
      handover: 'delivery',
      freight: brl(3500),
      shipping: sedexChoice(),
      moves: moves.map((key) => statusOf(c.workflow, key)),
      ...overrides,
    }),
  )
}

async function openOrder(state: OrderState, permissions: Permission[] = manage) {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions }))))
  serveOrder(server, state)
  vi.spyOn(window, 'open').mockReturnValue(null)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando o envio…'))
  await flushPromises()
  return app
}

const envio = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Envio"]')
const badge = (wrapper: VueWrapper) => wrapper.get('.order .header .enc-status-badge')
const withCode = shipmentOf({ kind: 'typed', state: 'posted', serviceName: undefined, tracking: correiosRef })

describe.each(cases)('a carrier order in $workflow.name', (c) => {
  it(`offers Mover para ${c.shippedLabel} as the one next step`, async () => {
    const state = carrierOrder(c, c.ready, [c.shipped, c.handedKey])
    state.shipments = shipmentsOf([withCode])
    state.answers.advance = () => HttpResponse.json({ ...state.order, status: statusOf(c.workflow, c.shipped), moves: [statusOf(c.workflow, c.handedKey)], version: 2 })
    const { wrapper } = await openOrder(state)

    const primary = wrapper.get('.advance .buttons button')
    expect(primary.text()).toBe(`Mover para ${c.shippedLabel}`)
    await primary.trigger('click')
    await flushPromises()

    expect(state.calls.advance?.[0]?.body).toEqual({ to: c.shipped, version: 1 })
    expect(badge(wrapper).text()).toBe(c.shippedLabel)
  })

  it('shows the Enviado badge in the color of Pronto with a truck, never by the label', async () => {
    const { wrapper } = await openOrder(carrierOrder(c, c.shipped, [c.handedKey]))

    expect(badge(wrapper).attributes('data-tone')).toBe('ready')
    expect(badge(wrapper).find('svg.tabler-icon-truck').exists()).toBe(true)
    expect(badge(wrapper).text()).toBe(c.shippedLabel)
  })

  it(`offers ${c.handedLabel} to whoever may confirm the delivery, and confirms it at once with no question`, async () => {
    const state = carrierOrder(c, c.shipped, [c.handedKey])
    state.answers.advance = () => HttpResponse.json({ ...state.order, status: statusOf(c.workflow, c.handedKey), moves: [], version: 2 })
    const { wrapper } = await openOrder(state)

    const primary = wrapper.get('.advance .buttons button')
    expect(primary.text()).toBe(`Mover para ${c.handedLabel}`)
    await primary.trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(state.calls.advance?.[0]?.body).toEqual({ to: c.handedKey, handover: 'delivery', version: 1 })
    expect(badge(wrapper).text()).toBe(c.handedLabel)
  })

  it('offers no next step to a role the API left no move for', async () => {
    const { wrapper } = await openOrder(carrierOrder(c, c.shipped, []), staff)

    expect(wrapper.find('.advance').exists()).toBe(false)
  })
})

describe.each(cases)('the hint in "Envio" ($workflow.name)', (c) => {
  it(`says what marks the order as ${c.shippedLabel} while it has no code`, async () => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).toContain(`Informe o código de rastreio ou compre a etiqueta para marcar como ${c.shippedLabel}.`)
  })

  it('goes away once a live shipment has its code', async () => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    state.shipments = shipmentsOf([withCode])
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).not.toContain('para marcar como')
  })

  it('stays when the only label was cancelled', async () => {
    const cancelled = carrierOrder(c, c.ready, [c.shipped])
    cancelled.shipments = shipmentsOf([shipmentOf({ state: 'cancelled' })])

    expect(envio((await openOrder(cancelled)).wrapper).text()).toContain('para marcar como')
  })

  it('is not there once the order is past Pronto', async () => {
    const shipped = carrierOrder(c, c.shipped, [c.handedKey])

    expect(envio((await openOrder(shipped)).wrapper).text()).not.toContain('para marcar como')
  })

  it('is not there for an order whose frete is the store\'s table', async () => {
    const table = carrierOrder(c, c.ready, [c.handedKey], { shipping: sedexChoice({ source: 'table' }) })

    expect(envio((await openOrder(table)).wrapper).text()).not.toContain('para marcar como')
  })
})

describe.each(cases)('what the API refuses ($workflow.name)', (c) => {
  it.each([
    ['tracking_code_missing', 'Informe o código de rastreio ou compre a etiqueta antes.'],
    ['not_delivered', 'O rastreio ainda não confirmou a entrega.'],
  ] as const)('shows the guard %s under the buttons', async (guard, message) => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    state.answers.advance = () => orderProblem('guard_failed', { guard })
    const { wrapper } = await openOrder(state)

    await wrapper.get('.advance .buttons button').trigger('click')
    await flushPromises()

    expect(plain(wrapper.get('.advance [role=alert]').text())).toBe(message)
  })

  it(`says only carrier orders pass through ${c.shippedLabel}, with the store's own word`, async () => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    state.answers.advance = () => orderProblem('shipped_not_applicable')
    const { wrapper } = await openOrder(state)

    await wrapper.get('.advance .buttons button').trigger('click')
    await flushPromises()

    expect(wrapper.get('.advance [role=alert]').text()).toBe(`Só pedidos com frete por transportadora passam por ${c.shippedLabel}.`)
  })
})

describe.each(cases)('typing a code ($workflow.name)', (c) => {
  it(`shows the status the answer moved the order to (${c.shippedLabel})`, async () => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    state.answers.code = () => {
      state.shipments = shipmentsOf([withCode])
      return HttpResponse.json({ order: { ...state.order, status: statusOf(c.workflow, c.shipped), moves: [], version: 2 }, shipment: withCode }, { status: 201 })
    }
    const { wrapper } = await openOrder(state)
    expect(badge(wrapper).text()).toBe(statusOf(c.workflow, c.ready).label)

    await button(envio(wrapper), 'Informar código de rastreio').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('correios')
    await field(dialog, 'Código de rastreio').setValue('AA123456789BR')
    await button(dialog, 'Salvar').trigger('click')
    await flushPromises()

    expect(state.calls.code?.[0]?.body).toEqual({ tracking: { carrier: 'correios', trackingCode: 'AA123456789BR' }, version: 1 })
    await waitFor(() => expect(badge(wrapper).text()).toBe(c.shippedLabel))
    expect(envio(wrapper).text()).not.toContain('para marcar como')
  })
})

describe.each(cases)('the next step while a code moves the order on (admin v2, $workflow.name)', (c) => {
  const next = (wrapper: VueWrapper) => wrapper.get('.summary__next')
  const buttonsIn = (wrapper: VueWrapper) => next(wrapper).findAll('button').map((b) => ({ text: b.text(), primary: b.classes().includes('enc-button--primary') }))

  it(`leads with "Informar código de rastreio", then the move to ${c.shippedLabel} as an outlined button`, async () => {
    const { wrapper } = await openOrder(carrierOrder(c, c.ready, [c.shipped]), staff)

    const buttons = buttonsIn(wrapper)
    expect(buttons.filter((b) => b.primary).map((b) => b.text)).toEqual(['Informar código de rastreio'])
    const code = buttons.findIndex((b) => b.text === 'Informar código de rastreio')
    const move = buttons.findIndex((b) => b.text === `Mover para ${c.shippedLabel}`)
    expect(code).toBeGreaterThanOrEqual(0)
    expect(move, 'Envio comes first in reading order').toBeGreaterThan(code)
    expect(wrapper.findAll('.enc-button--primary')).toHaveLength(1)
  })

  it('keeps the move as the one primary once a live shipment has its code', async () => {
    const state = carrierOrder(c, c.ready, [c.shipped])
    state.shipments = shipmentsOf([withCode])
    const { wrapper } = await openOrder(state, staff)

    expect(buttonsIn(wrapper).filter((b) => b.primary).map((b) => b.text)).toEqual([`Mover para ${c.shippedLabel}`])
  })

  it('keeps the move as the one primary for a frete of the store\'s table', async () => {
    const { wrapper } = await openOrder(carrierOrder(c, c.ready, [c.shipped], { shipping: sedexChoice({ source: 'table' }) }), staff)

    expect(buttonsIn(wrapper).filter((b) => b.primary).map((b) => b.text)).toEqual([`Mover para ${c.shippedLabel}`])
  })

  it('promotes nothing to a role that may not write the order', async () => {
    const { wrapper } = await openOrder(carrierOrder(c, c.ready, []), ['order:read'])

    expect(wrapper.findAll('.enc-button--primary')).toHaveLength(0)
  })
})
