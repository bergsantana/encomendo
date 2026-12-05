import type { Permission, TenantSettings } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing, workflows } from '../../testing/orders'
import { accountIn } from '../../testing/payments'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { shippingHandler } from './shipping/testkit'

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

const ownerPermissions: Permission[] = ['order:read', 'settings:read', 'settings:write', 'payment:account']

/** serve answers Configurações with the given settings, and the Asaas account as given (null: Asaas off on the server). */
function serve(settings: TenantSettings, account: ReturnType<typeof accountIn> | null = null) {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: ownerPermissions }))),
    todayHandler(),
    shippingHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings)),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
    http.get('*/api/v1/admin/payments/fees', () => HttpResponse.json({ items: [] })),
    ...(account === null ? [] : [http.get('*/api/v1/admin/payments/account', () => HttpResponse.json(account))]),
  )
}

async function openSettings() {
  const app = await openApp('/configuracoes')
  await waitFor(() => expect(app.wrapper.text()).toContain('Lista de status'))
  await flushPromises()
  return app
}

const plain = (text: string) => text.replace(/\u00a0/g, ' ')

/** captureSave answers the save with the settings it was sent, and keeps the body. */
function captureSave(answer: (body: Record<string, unknown>) => TenantSettings) {
  const bodies: Record<string, unknown>[] = []
  server.use(
    http.put('*/api/v1/admin/settings', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      bodies.push(body)
      return HttpResponse.json(answer(body))
    }),
  )
  return bodies
}

/** An answer of a server from before 0044 carried the old fields: the screen must not read them. */
const withOldFields = (overrides: Partial<TenantSettings> = {}): TenantSettings =>
  ({ ...settingsUsing(encomendaMontagem, overrides), paysAtCheckoutAvailable: true, paysAtCheckout: false, paysAtCheckoutSuggested: true }) as TenantSettings

describe('Prazos e sinal after ADR 0048', () => {
  it('has no "Pagar ao fazer o pedido" switch, no paused text and no suggestion, whatever the old fields say', async () => {
    serve(withOldFields({ asksDeposit: false }), accountIn('approved'))
    const { wrapper } = await openSettings()

    expect(wrapper.findAll('label').map((label) => label.text())).not.toContain('Pagar ao fazer o pedido')
    const text = plain(wrapper.text())
    expect(text).not.toContain('Pagar ao fazer o pedido')
    expect(text).not.toContain('Sua loja não pede sinal.')
    expect(text).not.toContain('Disponível com a conta do Asaas aprovada.')
    expect(wrapper.findAll('[role=group][aria-label="Sugestão: pagar ao fazer o pedido"]')).toHaveLength(0)
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Ligar')
  })

  it('says, under "Pedir sinal", how the client pays on the store page', async () => {
    serve(settingsUsing(encomendaMontagem), accountIn('approved'))
    const { wrapper } = await openSettings()

    expect(plain(wrapper.text())).toContain('Na página da loja, o cliente paga ao fazer o pedido, pelo Asaas. Sem o pagamento em 24 horas, o pedido é cancelado sozinho. Até ser pago, o pedido não aparece em Hoje, Compras nem Produção.')
    expect(plain(wrapper.text())).toContain('Desligado: nenhum pedido novo pede sinal. Na página da loja, o cliente paga o pedido todo ao fazer o pedido; o pedido feito pela equipe é confirmado assim que é feito.')
  })

  it('shows the same line when Asaas is off on the server,', async () => {
    serve(settingsUsing(encomendaMontagem))
    const off = await openSettings()
    expect(plain(off.wrapper.text())).toContain('Na página da loja, o cliente paga ao fazer o pedido, pelo Asaas.')
    off.wrapper.unmount()
  })

  it('asks "Desligar o sinal?" with the one text, whatever the account is', async () => {
    serve(withOldFields(), accountIn('under_review'))
    const { wrapper } = await openSettings()

    await field(wrapper, 'Pedir sinal').setValue(false)

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Desligar o sinal?')
    expect(plain(dialog.text())).toContain('Na página da loja, o cliente passa a pagar o pedido todo ao fazer o pedido. Pedidos feitos pela equipe são confirmados ao serem feitos, e as compras e a produção começam na hora. Pedidos já feitos continuam pedindo o sinal.')
    expect(button(dialog, 'Desligar').exists()).toBe(true)
    expect(button(dialog, 'Voltar').exists()).toBe(true)
  })

  it('never sends paysAtCheckout, even when the old fields are in the answer and the sinal goes off', async () => {
    serve(withOldFields(), accountIn('approved'))
    const bodies = captureSave((body) => withOldFields({ version: 8, asksDeposit: body.asksDeposit !== false }))
    const { wrapper } = await openSettings()

    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await field(wrapper, 'Pedir sinal').setValue(false)
    await button(wrapper.get('[role=dialog]'), 'Desligar').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(bodies).toHaveLength(2)
    expect(bodies[0]).not.toHaveProperty('paysAtCheckout')
    expect(bodies[1]).toMatchObject({ asksDeposit: false, version: 8 })
    expect(bodies[1]).not.toHaveProperty('paysAtCheckout')
  })

  it('shows no suggestion in Pagamento either', async () => {
    serve(withOldFields({ asksDeposit: false }), accountIn('approved'))
    const { wrapper } = await openSettings()

    expect(wrapper.get('section[aria-label="Pagamento"]').text()).not.toContain('Sua loja não pede sinal.')
  })
})
