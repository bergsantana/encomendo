import type { HistoryEntry, Order, OrderCheckout, OrderSummary, Permission, StatusWorkflow } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { brl, encomendaMontagem, orderAsAdmin, orderSummary, prontaEntrega, settingsUsing } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { historyText } from './historyText'
import { newOrderState, type OrderState, serveOrder } from './testkit'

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
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'purchase:write'],
  admin: ['order:read', 'order:write', 'order:manage'],
  staff: ['order:read', 'order:write'],
  viewer: ['order:read'],
}
const signedInAs = (role: Role) => server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: rights[role] }))))
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

const deadline = '2026-12-06T18:30:00Z'
const awaitingCheckout: OrderCheckout = { state: 'awaiting', kind: 'balance', amount: brl(129990), expiresAt: deadline }

/** storeOrder is a store page order placed under "Pagar ao fazer o pedido", in the given workflow. */
function storeOrder(workflow: StatusWorkflow, checkout: OrderCheckout | undefined, overrides: Partial<Order> = {}): OrderState {
  const order = orderAsAdmin(workflow, workflow.statuses[1]?.key, { origin: 'store', moves: [], editable: 'free', ...(checkout === undefined ? {} : { checkout }), ...overrides })
  return newOrderState(order)
}

async function openOrder(state: OrderState, role: Role = 'owner') {
  signedInAs(role)
  serveOrder(server, state)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await flushPromises()
  return app
}

const buttonNames = (wrapper: VueWrapper) => wrapper.findAll('button').map((candidate) => candidate.text())

describe('the list of orders', () => {
  const awaitingRow = orderSummary(encomendaMontagem, 'aguardando_sinal', { id: '0190f3c4-5e1a-7b2c-8d3e-000000000280', number: 'P-0280', origin: 'store', awaitingPayment: true })
  const normalRow = orderSummary(encomendaMontagem, 'comprando', { id: '0190f3c4-5e1a-7b2c-8d3e-000000000281', number: 'P-0281' })

  /** serve answers the list as the API does: without `scope`, the orders awaiting payment are left out. */
  function serve(workflow: StatusWorkflow = encomendaMontagem) {
    const seen: URL[] = []
    server.use(
      http.get('*/readyz', () => HttpResponse.json({ status: 'ok' })),
      http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(workflow))),
      http.get('*/api/v1/admin/orders', ({ request }) => {
        const url = new URL(request.url)
        seen.push(url)
        const rows: OrderSummary[] = url.searchParams.get('scope') === 'awaiting_payment' ? [awaitingRow] : [normalRow]
        return HttpResponse.json({ items: rows })
      }),
    )
    return seen
  }

  beforeEach(() => signedInAs('staff'))

  it('hides the unpaid orders by default', async () => {
    const seen = serve()
    const { wrapper } = await openApp('/pedidos')
    await waitFor(() => expect(wrapper.text()).toContain('P-0281'))

    expect(wrapper.text()).not.toContain('P-0280')
    expect(seen.at(-1)?.searchParams.get('scope')).toBeNull()
    expect(wrapper.get('.awaiting-chip').attributes('aria-pressed')).toBe('false')
  })

  it('lists them behind the chip "Aguardando pagamento", with the hint, and the address follows', async () => {
    const seen = serve()
    const { wrapper, router } = await openApp('/pedidos')
    await waitFor(() => expect(wrapper.text()).toContain('P-0281'))

    await wrapper.get('.awaiting-chip').trigger('click')
    await flushPromises()

    expect(seen.at(-1)?.searchParams.get('scope')).toBe('awaiting_payment')
    expect(wrapper.get('.awaiting-chip').attributes('aria-pressed')).toBe('true')
    expect(wrapper.text()).toContain('P-0280')
    expect(plain(wrapper.text())).toContain('Pedidos da loja que o cliente ainda não pagou. Não entram em Hoje, Compras nem Produção, e são cancelados sozinhos em 24 horas.')
    expect(router.currentRoute.value.query.scope).toBe('awaiting_payment')

    await wrapper.get('.awaiting-chip').trigger('click')
    await flushPromises()
    expect(seen.at(-1)?.searchParams.get('scope')).toBeNull()
    expect(wrapper.text()).toContain('P-0281')
  })

  it('opens already on the chip from the address, and keeps the tabs in the Tab order', async () => {
    const seen = serve()
    const { wrapper } = await openApp('/pedidos?scope=awaiting_payment')
    await waitFor(() => expect(wrapper.text()).toContain('P-0280'))

    expect(seen.at(-1)?.searchParams.get('scope')).toBe('awaiting_payment')
    expect(wrapper.findAll('[role=tab]').filter((tab) => tab.attributes('tabindex') === '0')).toHaveLength(1)
  })

  it.each([
    ['the repair list', encomendaMontagem],
    ['the ready-stock list', prontaEntrega],
  ])('shows "Aguardando pagamento" in place of the status word, with %s', async (_name, workflow) => {
    serve(workflow)
    const { wrapper } = await openApp('/pedidos?scope=awaiting_payment')
    await waitFor(() => expect(wrapper.text()).toContain('P-0280'))

    const row = wrapper.get('tbody tr')
    expect(row.get('[data-tone="neutral"]').text()).toBe('Aguardando pagamento')
    // The order's own status word, whatever the store's list calls it, is not shown.
    expect(row.text()).not.toContain(awaitingRow.status.label)
  })

  it('says when there is none', async () => {
    server.use(
      http.get('*/readyz', () => HttpResponse.json({ status: 'ok' })),
      http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
      http.get('*/api/v1/admin/orders', () => HttpResponse.json({ items: [] })),
    )
    const { wrapper } = await openApp('/pedidos?scope=awaiting_payment')

    await waitFor(() => expect(wrapper.text()).toContain('Nenhum pedido aguardando pagamento.'))
  })
})

describe('the order screen while it awaits the payment', () => {
  it.each([
    ['the repair list', encomendaMontagem],
    ['the ready-stock list', prontaEntrega],
  ])('shows the word in place of the status, the banner and the deadline, with %s', async (_name, workflow) => {
    const state = storeOrder(workflow, awaitingCheckout)
    const { wrapper } = await openOrder(state)

    expect(wrapper.get('[data-tone="neutral"]').text()).toBe('Aguardando pagamento')
    expect(wrapper.findAll('[data-tone]').map((badge) => badge.text())).not.toContain(state.order.status.label)
    // 18:30 UTC is 15:30 in the store's zone (Brasília), a Sunday.
    expect(plain(wrapper.get('[aria-label="Aguardando pagamento"]').text())).toContain('Aguardando pagamento do cliente. O pedido entra na fila quando for pago, e é cancelado sozinho em domingo, 15:30.')
  })

  it('offers the owner "Cancelar pedido", "Enviar link" and "Liberar sem o pagamento", and nothing that works the order', async () => {
    const { wrapper } = await openOrder(storeOrder(encomendaMontagem, awaitingCheckout, { handover: 'delivery' }))

    expect(buttonNames(wrapper)).toContain('Liberar sem o pagamento')
    await button(wrapper, 'Mais ações').trigger('click')
    expect(buttonNames(wrapper)).toEqual(expect.arrayContaining(['Cancelar pedido', 'Enviar link de acompanhamento']))
    expect(wrapper.findAll('a').map((link) => link.text())).not.toContain('Alterar pedido')
    const names = buttonNames(wrapper)
    for (const gone of ['Registrar pagamento', 'Cobrar pelo Asaas', 'Liberar sem sinal', 'Alterar data']) expect(names, gone).not.toContain(gone)
    expect(names.some((name) => name.startsWith('Mover para'))).toBe(false)
    expect(wrapper.findAll('h2').map((heading) => heading.text())).not.toContain('Envio')
  })

  it('does not send the team to Compras for an item nobody buys yet, as it does once the order is in the flow', async () => {
    const waiting = await openOrder(storeOrder(encomendaMontagem, awaitingCheckout))
    expect(waiting.wrapper.find('a[aria-label^="Ver em Compras"]').exists()).toBe(false)

    const flowing = await openOrder(storeOrder(encomendaMontagem, { ...awaitingCheckout, state: 'paid' }))
    expect(flowing.wrapper.find('a[aria-label^="Ver em Compras"]').exists()).toBe(true)
  })

  it('leaves "Liberar sem o pagamento" to the owner, and the menu to those who may use it', async () => {
    const admin = await openOrder(storeOrder(encomendaMontagem, awaitingCheckout), 'admin')
    expect(buttonNames(admin.wrapper)).not.toContain('Liberar sem o pagamento')
    await button(admin.wrapper, 'Mais ações').trigger('click')
    expect(buttonNames(admin.wrapper)).toEqual(expect.arrayContaining(['Cancelar pedido', 'Enviar link de acompanhamento']))

    const staff = await openOrder(storeOrder(encomendaMontagem, awaitingCheckout), 'staff')
    expect(buttonNames(staff.wrapper)).not.toContain('Liberar sem o pagamento')
    await button(staff.wrapper, 'Mais ações').trigger('click')
    expect(buttonNames(staff.wrapper)).toContain('Enviar link de acompanhamento')
    expect(buttonNames(staff.wrapper)).not.toContain('Cancelar pedido')

    const viewer = await openOrder(storeOrder(encomendaMontagem, awaitingCheckout), 'viewer')
    expect(buttonNames(viewer.wrapper)).not.toContain('Liberar sem o pagamento')
    expect(buttonNames(viewer.wrapper)).not.toContain('Mais ações')
    expect(viewer.wrapper.get('[aria-label="Aguardando pagamento"]').text()).toContain('Aguardando pagamento do cliente.')
  })

  it('asks first, then releases without the payment', async () => {
    const state = storeOrder(encomendaMontagem, awaitingCheckout)
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Liberar sem o pagamento').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Liberar sem o pagamento?')
    expect(dialog.text()).toContain('Liberar sem o pagamento? O pedido entra na fila agora, e o cliente paga depois pelo link do pedido, por Pix ou cartão.')
    await button(dialog, 'Liberar').trigger('click')
    await flushPromises()

    expect(state.calls.release?.[0]?.body).toEqual({ version: 1 })
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('says to release or cancel when the server refuses with awaiting_checkout_payment', async () => {
    const state = storeOrder(encomendaMontagem, awaitingCheckout)
    state.answers.tracking = () =>
      HttpResponse.json(
        { type: 'about:blank', title: 'Este pedido aguarda o pagamento do cliente. Libere sem o pagamento ou cancele.', status: 409, code: 'awaiting_checkout_payment' },
        { status: 409, headers: { 'Content-Type': 'application/problem+json' } },
      )
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Mais ações').trigger('click')
    await button(wrapper, 'Enviar link de acompanhamento').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=alert]').text()).toContain('Este pedido aguarda o pagamento do cliente. Libere sem o pagamento ou cancele.')
  })

  it('cancels with a reason, as any open order', async () => {
    const state = storeOrder(encomendaMontagem, awaitingCheckout)
    const { wrapper } = await openOrder(state, 'admin')

    await button(wrapper, 'Mais ações').trigger('click')
    await button(wrapper, 'Cancelar pedido').trigger('click')
    expect(wrapper.get('[role=dialog]').text()).toContain('Cancelar o pedido P-0231?')
  })

  it('shows the order as usual when there is no checkout', async () => {
    const { wrapper } = await openOrder(storeOrder(encomendaMontagem, undefined, { moves: orderAsAdmin().moves }))

    expect(wrapper.find('[aria-label="Aguardando pagamento"]').exists()).toBe(false)
    expect(buttonNames(wrapper)).toContain('Liberar sem sinal')
  })
})

describe('the order screen after the wait', () => {
  it('says it was paid at checkout, under the payments', async () => {
    const { wrapper } = await openOrder(storeOrder(encomendaMontagem, { ...awaitingCheckout, state: 'paid' }))

    expect(wrapper.text()).toContain('Pago ao fazer o pedido')
    expect(wrapper.find('[aria-label="Aguardando pagamento"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-tone="neutral"]').map((badge) => badge.text())).not.toContain('Aguardando pagamento')
  })

  it('says who released it, from the history', async () => {
    const state = storeOrder(encomendaMontagem, { ...awaitingCheckout, state: 'released' })
    state.history = [{ kind: 'released', at: '2026-11-29T12:00:00Z', by: { id: 'u', name: 'Ana' }, checkout: true }]
    const { wrapper } = await openOrder(state)

    await waitFor(() => expect(wrapper.text()).toContain('Liberado sem o pagamento por Ana'))
  })

  it('says "Cancelado pelo sistema" when it expired', async () => {
    const state = storeOrder(encomendaMontagem, { ...awaitingCheckout, state: 'expired' }, { cancelReason: 'Não foi pago em 24 horas.' })
    state.order = { ...state.order, status: { key: 'cancelado', label: 'Cancelado', clientLabel: 'Cancelado', phase: 'cancelled' } }
    const { wrapper } = await openOrder(state)

    expect(wrapper.get('[aria-label="Pedido cancelado por falta de pagamento"]').text()).toBe('Cancelado pelo sistema: não foi pago em 24 horas.')
    expect(buttonNames(wrapper)).not.toContain('Liberar sem o pagamento')
  })

  it.each([
    ['refunding', 'Pagamento feito depois do cancelamento: devolvendo pelo Asaas'],
    ['refunded', 'Pagamento devolvido pelo sistema'],
    ['to_refund', 'A devolver: o pagamento veio depois do cancelamento e a devolução automática falhou. Devolva pelo Asaas.'],
  ] as const)('shows the late payment: %s', async (latePayment, words) => {
    const state = storeOrder(encomendaMontagem, { ...awaitingCheckout, state: 'expired', latePayment })
    const { wrapper } = await openOrder(state)

    expect(wrapper.get('[aria-label="Pedido cancelado por falta de pagamento"]').text()).toContain(words)
  })
})

describe('the history of "Pagar ao fazer o pedido" (ADR 0046)', () => {
  const at = '2026-11-28T12:00:00Z'
  const ana = { id: '01936d1e-8b5a-7c2e-9f3a-000000000001', name: 'Ana' }

  it.each<[string, HistoryEntry, string]>([
    ['the order made with the payment at checkout', { kind: 'created', at, by: null, origin: 'store', checkout: true }, 'Pedido feito pela página da loja, com pagamento ao fazer o pedido'],
    ['a store page order without it', { kind: 'created', at, by: null, origin: 'store' }, 'Pedido feito pela página da loja'],
    ['the system\'s cancel', { kind: 'cancelled', at, by: null, reason: 'Não foi pago em 24 horas.', checkout: true }, 'O sistema cancelou o pedido: não foi pago em 24 horas.'],
    ['a cancel by a person', { kind: 'cancelled', at, by: ana, reason: 'Cliente desistiu', checkout: true }, 'Ana cancelou: Cliente desistiu'],
    ['the owner\'s release', { kind: 'released', at, by: ana, checkout: true }, 'Ana liberou o pedido sem o pagamento'],
    ['a release without the sinal', { kind: 'released', at, by: ana }, 'Ana liberou o pedido sem o sinal'],
    ['the refund of a late Pix', { kind: 'payment_refunded', at, by: null, checkout: true, amount: brl(12000), paymentMethod: 'pix', online: true }, 'O sistema devolveu o pagamento de R$ 120,00 (Pix, Asaas), feito depois do cancelamento'],
    ['the refund of a late card', { kind: 'payment_refunded', at, by: null, checkout: true, amount: brl(12000), paymentMethod: 'cartao_credito', online: true }, 'O sistema devolveu o pagamento de R$ 120,00 (Cartão de crédito, Asaas), feito depois do cancelamento'],
    ['a refund of an overpayment', { kind: 'payment_refunded', at, by: null, amount: brl(12000) }, 'O sistema registrou a devolução de R$ 120,00 (Asaas)'],
  ])('words %s', (_, entry, text) => {
    expect(plain(historyText(entry, []))).toBe(text)
  })
})
