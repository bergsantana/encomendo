import type { Permission, ShippingSettings, Today } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaEnviado, encomendaMontagem, orderSummary, prontaEntrega, prontaEntregaEnviado } from '../../testing/orders'
import { emptyToday, todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'

// Hoje's two entries of milestone 11 (ADR 0038): the Dono's "Reconecte o Melhor
// Envio" and, for everyone who writes orders, an order the carrier posted that
// is still short of handed over.

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const owner: Permission[] = ['order:read', 'order:write', 'settings:read', 'settings:write', 'shipping:connect']

function shipping(state: 'none' | 'connected' | 'needs_reconnect', enabled = true): ShippingSettings {
  return { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: enabled, connection: { state } }
}

async function openHoje(role: 'owner' | 'admin' | 'staff', permissions: Permission[], today: Today = emptyToday, settings: ShippingSettings | null = null) {
  let asked = 0
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))),
    todayHandler(today),
    ...(settings === null
      ? []
      : [
          http.get('*/api/v1/admin/shipping/settings', () => {
            asked += 1
            return HttpResponse.json(settings)
          }),
        ]),
  )
  const app = await openApp('/hoje')
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando'))
  await flushPromises()
  return { ...app, asked: () => asked }
}

const needs = (wrapper: Awaited<ReturnType<typeof openHoje>>['wrapper']) => wrapper.findAll('#needs-you-list li').map((li) => li.text().replace(/\s+/g, ' ').trim())

describe('"Reconecte o Melhor Envio" for the Dono', () => {
  it('lists the sentence with "Reconectar", which opens Configurações › Envio', async () => {
    const { wrapper } = await openHoje('owner', owner, emptyToday, shipping('needs_reconnect'))

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain('Reconecte o Melhor Envio para calcular fretes.')
    expect(needs(wrapper)[0]).toContain('Reconectar')
    expect(wrapper.get('#needs-you-list a.entry').attributes('href')).toBe('/configuracoes#envio')
  })

  it.each(['none', 'connected'] as const)('says nothing while the link is %s', async (state) => {
    const { wrapper } = await openHoje('owner', owner, emptyToday, shipping(state))

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
  })

  it('says nothing while the server has Melhor Envio off', async () => {
    const { wrapper } = await openHoje('owner', owner, emptyToday, shipping('needs_reconnect', false))

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
  })

  it('is never asked for by a role that does not connect', async () => {
    const { wrapper, asked } = await openHoje('admin', ['order:read', 'order:write'], emptyToday, shipping('needs_reconnect'))

    expect(asked()).toBe(0)
    expect(wrapper.text()).toContain('Nada precisa de você agora.')
  })

  it('leaves it out, with no error, when the settings cannot be read', async () => {
    server.use(http.get('*/api/v1/admin/shipping/settings', () => new HttpResponse(null, { status: 500 })))
    const { wrapper } = await openHoje('owner', owner)

    expect(wrapper.text()).toContain('Nada precisa de você agora.')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('an order the carrier posted but is still not handed over', () => {
  const posted = (workflow: typeof encomendaMontagem, key: string): Today => ({
    ...emptyToday,
    needsYou: [{ kind: 'carrier_posted', order: orderSummary(workflow, key), days: 1 }],
  })

  it.each([
    [encomendaMontagem, 'em_montagem'],
    [prontaEntrega, 'separando'],
  ] as const)('reads "{P-0231} {cliente} Postado, mas ainda em {status}." with the status of its own workflow (%#)', async (workflow, key) => {
    const status = workflow.statuses.find((candidate) => candidate.key === key)
    if (status === undefined) throw new Error(`no status ${key}`)
    const { wrapper } = await openHoje('admin', ['order:read', 'order:write'], posted(workflow, key))

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain(`P-0231 João Pereira Postado, mas ainda em ${status.label}.`)
    expect(needs(wrapper)[0]).toContain('Abrir pedido')
    expect(wrapper.get('#needs-you-list a.entry').attributes('href')).toMatch(/^\/pedidos\//)
  })
})

describe('the carrier needs of ADR 0041', () => {
  const need = (workflow: typeof encomendaMontagem, key: string, kind: 'carrier_delivered' | 'carrier_undelivered' | 'shipped_long', days?: number): Today => ({
    ...emptyToday,
    needsYou: [{ kind, order: orderSummary(workflow, key), ...(days === undefined ? {} : { days }) }],
  })

  it.each([
    [encomendaEnviado, 'enviado', 'Enviado'],
    [prontaEntregaEnviado, 'a_caminho', 'A caminho'],
  ] as const)('reads "{P-0231} {cliente} Entregue pela transportadora, mas ainda em {status}." with the status of its own workflow (%#)', async (workflow, key, label) => {
    const { wrapper } = await openHoje('admin', ['order:read', 'order:write'], need(workflow, key, 'carrier_delivered', 2))

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain(`P-0231 João Pereira Entregue pela transportadora, mas ainda em ${label}.`)
    expect(needs(wrapper)[0]).toContain('Abrir pedido')
    expect(wrapper.get('#needs-you-list a.entry').attributes('href')).toMatch(/^\/pedidos\//)
  })

  it.each([
    [encomendaEnviado, 'enviado'],
    [prontaEntregaEnviado, 'a_caminho'],
  ] as const)('reads "{P-0231} {cliente} Não entregue pela transportadora." (%#)', async (workflow, key) => {
    const { wrapper } = await openHoje('admin', ['order:read', 'order:write'], need(workflow, key, 'carrier_undelivered'))

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain('P-0231 João Pereira Não entregue pela transportadora.')
    expect(needs(wrapper)[0]).toContain('Abrir pedido')
  })

  it.each([
    [encomendaEnviado, 'enviado', 7, 'Enviado há 7 dias: confira a entrega.'],
    [prontaEntregaEnviado, 'a_caminho', 1, 'A caminho há 1 dia: confira a entrega.'],
  ] as const)('reads "{status} há {n} dias: confira a entrega." with the store\'s word and the server\'s days (%#)', async (workflow, key, days, sentence) => {
    const { wrapper } = await openHoje('admin', ['order:read', 'order:write'], need(workflow, key, 'shipped_long', days))

    await waitFor(() => expect(needs(wrapper)).toHaveLength(1))
    expect(needs(wrapper)[0]).toContain(`P-0231 João Pereira ${sentence}`)
    expect(needs(wrapper)[0]).toContain('Abrir pedido')
  })
})
