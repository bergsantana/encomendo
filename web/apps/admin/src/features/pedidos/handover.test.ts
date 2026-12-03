import type { Order, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { correiosRef, encomendaMontagem, orderAsAdmin, prontaEntrega, shipmentOf, shipmentsOf } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { newOrderState, serveOrder } from './testkit'

// "Como o pedido foi entregue?" with the optional "Transportadora" and "Código
// de rastreio" of "Marcar como entregue" (ADR 0038), in two workflows.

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

const rights: Permission[] = ['order:read', 'order:write', 'order:manage']
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

const workflows = [
  ['Entregue', 'pronto', encomendaMontagem],
  ['Retirado', 'separado', prontaEntrega],
] as const

async function openReady(workflow: typeof encomendaMontagem, statusKey: string, overrides: Partial<Order> = {}) {
  const state = newOrderState(orderAsAdmin(workflow, statusKey, { handover: 'delivery', ...overrides }))
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions: rights }))))
  serveOrder(server, state)
  vi.spyOn(window, 'open').mockReturnValue(null)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await flushPromises()
  return { ...app, state }
}

describe.each(workflows)('moving to %s', (label, statusKey, workflow) => {
  it('shows the optional carrier and code under "Entrega", with the hint, and none under "Retirada na loja"', async () => {
    const { wrapper } = await openReady(workflow, statusKey)

    await button(wrapper, `Mover para ${label}`).trigger('click')
    const dialog = wrapper.get('[role=dialog]')

    expect(dialog.get('h2').text()).toBe('Como o pedido foi entregue?')
    expect(field(dialog, 'Transportadora').element).toBeInstanceOf(HTMLSelectElement)
    expect(Array.from((field(dialog, 'Transportadora').element as HTMLSelectElement).options).map((option) => option.text)).toEqual(['Escolha a transportadora', 'Correios', 'Jadlog', 'Loggi', 'J&T Express', 'Total Express', 'Outra'])
    expect(dialog.text()).toContain('Opcional. Com o código, o cliente acompanha a entrega pelo link do pedido.')
    await field(dialog, 'Retirada na loja').setValue(true)
    expect(dialog.findAll('label').map((l) => l.text())).not.toContain('Código de rastreio')
  })

  it('moves with no shipment when both are blank', async () => {
    const { wrapper, state } = await openReady(workflow, statusKey)

    await button(wrapper, `Mover para ${label}`).trigger('click')
    await button(wrapper.get('[role=dialog]'), `Mover para ${label}`).trigger('click')
    await flushPromises()

    expect(state.calls.advance?.[0]?.body).toEqual({ to: expect.any(String), handover: 'delivery', version: 1 })
    expect(state.calls.advance?.[0]?.body).not.toHaveProperty('shipment')
  })

  it('sends the carrier and the code, and offers "Enviar código pelo WhatsApp" with "Pedido entregue."', async () => {
    const { wrapper, state } = await openReady(workflow, statusKey)
    const done = orderAsAdmin(workflow, workflow.statuses.find((status) => status.phase === 'handed_over')?.key ?? '', { handover: 'delivery', version: 2, moves: [] })
    state.answers.advance = () => {
      state.shipments = shipmentsOf([shipmentOf({ kind: 'typed', state: 'posted', tracking: correiosRef })])
      return HttpResponse.json(done)
    }

    await button(wrapper, `Mover para ${label}`).trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('correios')
    await field(dialog, 'Código de rastreio').setValue('AA123456789BR')
    await button(dialog, `Mover para ${label}`).trigger('click')
    await flushPromises()

    expect(state.calls.advance?.[0]?.body).toMatchObject({ handover: 'delivery', shipment: { carrier: 'correios', trackingCode: 'AA123456789BR' } })
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    expect(wrapper.text()).toContain('Pedido entregue.')
    await waitFor(() => expect(wrapper.findAll('button').map((b) => b.text())).toContain('Enviar código pelo WhatsApp'))
    expect(plain(wrapper.text())).toContain('Código de rastreio: AA123456789BR (Correios)')
  })

  it('does not send what was typed once "Retirada na loja" is chosen', async () => {
    const { wrapper, state } = await openReady(workflow, statusKey)

    await button(wrapper, `Mover para ${label}`).trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('jadlog')
    await field(dialog, 'Código de rastreio').setValue('JD123')
    await field(dialog, 'Retirada na loja').setValue(true)
    await button(dialog, `Mover para ${label}`).trigger('click')
    await flushPromises()

    expect(state.calls.advance?.[0]?.body).toMatchObject({ handover: 'pickup' })
    expect(state.calls.advance?.[0]?.body).not.toHaveProperty('shipment')
  })
})

describe('the checks and the refusals of the carrier and code', () => {
  it('needs both once one is typed, and names the missing one before calling', async () => {
    const { wrapper, state } = await openReady(encomendaMontagem, 'pronto')

    await button(wrapper, 'Mover para Entregue').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Código de rastreio').setValue('AA123456789BR')
    await button(dialog, 'Mover para Entregue').trigger('click')
    await flushPromises()

    expect(dialog.text()).toContain('Escolha a transportadora.')
    expect(field(dialog, 'Transportadora').attributes('aria-invalid')).toBe('true')
    expect(state.calls.advance).toBeUndefined()
  })

  it('shows the API\'s message next to the field it names, with the dialog kept open', async () => {
    const { wrapper, state } = await openReady(encomendaMontagem, 'pronto')
    state.answers.advance = () =>
      HttpResponse.json({ status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'shipment.trackingCode', message: 'Use só letras, números e hífen, até 40 caracteres.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } })

    await button(wrapper, 'Mover para Entregue').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('jadlog')
    await field(dialog, 'Código de rastreio').setValue('JD1')
    await button(dialog, 'Mover para Entregue').trigger('click')
    await flushPromises()

    expect(field(dialog, 'Código de rastreio').attributes('aria-invalid')).toBe('true')
    expect(dialog.text()).toContain('Use só letras, números e hífen, até 40 caracteres.')
  })
})
