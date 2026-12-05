import type { HistoryEntry, Order, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, orderAsAdmin, orderProblem } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { adId } from '../anuncios/testkit'
import { connectedMeta } from '../settings/ads/testkit'
import { historyText } from './historyText'
import { newOrderState, type OrderState, serveOrder } from './testkit'

// The order screen's "Veio do anúncio" and the measuring record with "Parar a
// medição" (ADR 0043, phase 4): staff data, shown to every role that reads the
// order, stopped by whoever writes orders, never on a client's page.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

type Role = 'owner' | 'admin' | 'staff' | 'viewer'
const rights: Record<Role, Permission[]> = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'ads:read'],
  admin: ['order:read', 'order:write', 'order:manage', 'ads:read'],
  staff: ['order:read', 'order:write', 'ads:read'],
  viewer: ['order:read'],
}
const signedInAs = (role: Role) => server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: rights[role] }))))
beforeEach(() => signedInAs('admin'))

const acceptedAt = '2026-11-28T15:00:00Z'
const stoppedAt = '2026-11-30T10:30:00Z'
const fromPage = { id: adId, name: 'Banco Scrambler', via: 'store_page' as const }

function storeOrder(overrides: Partial<Order> = {}): OrderState {
  return newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { origin: 'store', createdAt: acceptedAt, fromAd: fromPage, measurement: { acceptedAt }, ...overrides }))
}

async function openOrder(state: OrderState, role: Role = 'admin', meta: 'on' | 'off' = 'on') {
  signedInAs(role)
  serveOrder(server, state)
  server.use(http.get('*/api/v1/admin/ads/meta/connection', () => (meta === 'on' ? HttpResponse.json(connectedMeta) : orderProblem('not_found'))))
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await flushPromises()
  return app
}

/** block is the section "Pedido da loja", found by its heading (an h3 under "Cliente", admin v2). */
function block(wrapper: VueWrapper) {
  const found = wrapper.findAll('section').find((section) => section.element.querySelector(':scope > h3')?.textContent?.trim() === 'Pedido da loja')
  if (found === undefined) throw new Error('no store block')
  return found
}
const said = (wrapper: VueWrapper) => block(wrapper).text().replace(/\s+/g, ' ')

describe('"Veio do anúncio"', () => {
  it('names the ad under "Feito pela página da loja", as a link to the ad, with the consent record', async () => {
    const { wrapper } = await openOrder(storeOrder())

    expect(said(wrapper)).toContain('Feito pela página da loja em 28/11/2026')
    expect(said(wrapper)).toContain('Veio do anúncio Banco Scrambler')
    expect(block(wrapper).get('a').attributes('href')).toBe(`/anuncios/${adId}`)
    expect(said(wrapper)).toContain('Medição dos anúncios: o cliente aceitou em 28/11/2026.')
  })

  it('is plain text when the role does not read Anúncios, and when the server has Anúncios off', async () => {
    const viewer = await openOrder(storeOrder(), 'viewer')
    expect(said(viewer.wrapper)).toContain('Veio do anúncio Banco Scrambler')
    expect(block(viewer.wrapper).find('a').exists()).toBe(false)
    viewer.wrapper.unmount()

    const off = await openOrder(storeOrder(), 'admin', 'off')
    expect(said(off.wrapper)).toContain('Veio do anúncio Banco Scrambler')
    expect(block(off.wrapper).find('a').exists()).toBe(false)
  })

  it('says "Veio do formulário do anúncio" for an order made from an Interessado, with no consent line and no store line', async () => {
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { origin: 'admin', fromAd: { ...fromPage, via: 'lead_form' } })))

    expect(said(wrapper)).toContain('Veio do formulário do anúncio Banco Scrambler')
    expect(said(wrapper)).not.toContain('Feito pela página da loja')
    expect(said(wrapper)).not.toContain('Medição dos anúncios')
    expect(wrapper.findAll('button').some((found) => found.text() === 'Parar a medição')).toBe(false)
  })

  it('shows nothing of ads on an order that came from none', async () => {
    const { wrapper } = await openOrder(storeOrder({ fromAd: undefined, measurement: undefined }))

    expect(wrapper.text()).not.toContain('Veio do anúncio')
    expect(wrapper.text()).not.toContain('Medição dos anúncios')
    expect(wrapper.text()).not.toContain('Parar a medição')
  })

  it('keeps the consent record of a store order whose ad is unknown, without "Veio do anúncio"', async () => {
    const { wrapper } = await openOrder(storeOrder({ fromAd: undefined }))

    expect(said(wrapper)).toContain('Medição dos anúncios: o cliente aceitou em 28/11/2026.')
    expect(said(wrapper)).not.toContain('Veio do anúncio')
  })
})

describe('"Parar a medição"', () => {
  /** serveStop answers the stop: the order as the API sends it, with `stoppedAt` and without the ad. */
  function serveStop(state: OrderState) {
    state.answers.stopMeasurement = () => {
      state.order = { ...state.order, fromAd: undefined, measurement: { acceptedAt, stoppedAt }, version: state.order.version + 1 }
      return HttpResponse.json(state.order)
    }
  }

  it.each<Role>(['owner', 'admin', 'staff'])('is offered to %s', async (role) => {
    const { wrapper } = await openOrder(storeOrder(), role)

    expect(wrapper.findAll('button').some((found) => found.text() === 'Parar a medição')).toBe(true)
  })

  it('is not offered to a viewer, who still reads the record', async () => {
    const { wrapper } = await openOrder(storeOrder(), 'viewer')

    expect(said(wrapper)).toContain('Medição dos anúncios: o cliente aceitou em 28/11/2026.')
    expect(wrapper.findAll('button').some((found) => found.text() === 'Parar a medição')).toBe(false)
  })

  it('asks first, in the design document\'s words, and "Voltar" sends nothing', async () => {
    const state = storeOrder()
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Parar a medição').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Parar a medição deste pedido? Nada mais deste pedido vai para a Meta, e ele deixa de contar nos resultados do anúncio. O que já foi enviado fica com a Meta.')
    await button(dialog, 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(state.calls.stopMeasurement).toBeUndefined()
  })

  it('stops it, says "Medição parada.", and the record reads as stopped with the ad gone', async () => {
    const state = storeOrder()
    serveStop(state)
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Parar a medição').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Parar a medição').trigger('click')
    await flushPromises()

    expect(state.calls.stopMeasurement).toHaveLength(1)
    expect(state.calls.stopMeasurement?.[0]?.body).toEqual({})
    expect(wrapper.text()).toContain('Medição parada.')
    expect(said(wrapper)).toContain('Medição dos anúncios parada em 30/11/2026.')
    expect(said(wrapper)).not.toContain('Veio do anúncio')
    expect(said(wrapper)).not.toContain('o cliente aceitou')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.findAll('button').some((found) => found.text() === 'Parar a medição')).toBe(false)
  })

  it('shows a refusal inside the dialog and keeps the record', async () => {
    const state = storeOrder()
    state.answers.stopMeasurement = () => orderProblem('invalid')
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Parar a medição').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Parar a medição').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog]').find('[role=alert]').exists()).toBe(true)
    expect(said(wrapper)).toContain('o cliente aceitou em 28/11/2026')
  })
})

describe('the history line of a stopped measuring', () => {
  it('says who stopped it', () => {
    const entry: HistoryEntry = { kind: 'measurement_stopped', at: stoppedAt, by: { id: '01936d1e-8b5a-7c2e-9f3a-000000000001', name: 'Ana' } }

    expect(historyText(entry, [])).toBe('Ana parou a medição dos anúncios')
  })
})
