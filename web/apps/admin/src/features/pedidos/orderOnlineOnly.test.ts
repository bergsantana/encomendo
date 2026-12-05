import type { Order, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { brl, encomendaMontagem, orderAsAdmin, orderAsOwner, orderProblem } from '../../testing/orders'
import { attempt, charge } from '../../testing/payments'
import { waitFor } from '../../testing/waits'
import { newOrderState, type OrderState, serveOrder } from './testkit'

// A store page order is paid only through Asaas (ADR 0048): no "Registrar pagamento",
// the sentences that say so, a saldo under the online minimum, the anticipation of a
// card payment for the Dono, and the refusal of an old screen.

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

type Role = 'owner' | 'admin' | 'staff' | 'viewer'
const rights: Record<Role, Permission[]> = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'customer:write', 'finance:read', 'payment:account'],
  admin: ['order:read', 'order:write', 'order:manage', 'customer:write'],
  staff: ['order:read', 'order:write'],
  viewer: ['order:read'],
}
const signedInAs = (role: Role) => server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: rights[role] }))))

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const chargeId = '0190f3c4-5e1a-7b2c-8d3e-000000008001'
const attemptId = '0190f3c4-5e1a-7b2c-8d3e-000000008101'
const paymentId = '0190f3c4-5e1a-7b2c-8d3e-000000005001'
const onlinePayment = { id: paymentId, kind: 'deposit' as const, amount: brl(30000), method: 'cartao_credito' as const, recordedBy: { id: '', name: '' }, recordedAt: '2026-11-28T12:00:00Z' }

/** serveCharges answers the Cobranças list with the account's state and the online minimum; a null list leaves Asaas off (404). */
function serveCharges(list: ReturnType<typeof charge>[] | null, gate: { approved?: boolean } = {}) {
  if (list === null) return
  server.use(http.get('*/api/v1/admin/orders/:id/charges', () => HttpResponse.json({ items: list, approved: gate.approved ?? true, minimum: brl(500) })))
}

async function openOrder(state: OrderState, role: Role = 'owner') {
  signedInAs(role)
  serveOrder(server, state)
  vi.spyOn(window, 'open').mockReturnValue(null)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await flushPromises()
  return app
}

const storeOrder = (overrides: Partial<Order> = {}) => newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado', { origin: 'store', onlineOnly: true, ...overrides }))
const paymentsSection = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Pagamentos"]')

const soleSentence = 'Pedido da página da loja: pago só pelo Asaas. Para o saldo, use Cobrar pelo Asaas.'
const noAccountSentence = 'Pedido da página da loja: pago só pelo Asaas. Não é possível cobrar enquanto a conta do Asaas da loja não estiver aprovada.'

describe('a store page order', () => {
  it.each(['owner', 'admin', 'staff'] as const)('has no "Registrar pagamento" for the %s, and says it is paid only by Asaas', async (role) => {
    serveCharges([])
    const { wrapper } = await openOrder(storeOrder(), role)

    const payments = paymentsSection(wrapper)
    expect(payments.findAll('button').map((b) => b.text())).not.toContain('Registrar pagamento')
    expect(plain(payments.text())).toContain(soleSentence)
    expect(button(payments, 'Cobrar pelo Asaas').exists()).toBe(true)
  })

  it('says nothing to the Visualizador, who records nothing either way', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(storeOrder(), 'viewer')

    expect(plain(paymentsSection(wrapper).text())).not.toContain('pago só pelo Asaas')
  })

  it('says charging is not possible without an approved account, and sends the Dono to Pagamento', async () => {
    serveCharges([], { approved: false })
    const { wrapper } = await openOrder(storeOrder())

    const payments = paymentsSection(wrapper)
    expect(plain(payments.text())).toContain(noAccountSentence)
    expect(plain(payments.text())).not.toContain('Para o saldo, use Cobrar pelo Asaas.')
    expect(payments.findAll('button').map((b) => b.text())).toEqual([])
    const link = payments.findAll('a').find((a) => a.text() === 'Ir para Pagamento')
    expect(link).toBeDefined()
    expect(link?.attributes('href')).toBe('/configuracoes#pagamento')
  })

  it('gives the Admin the same sentence, with no link to a section only the Dono opens', async () => {
    serveCharges([], { approved: false })
    const { wrapper } = await openOrder(storeOrder(), 'admin')

    expect(plain(paymentsSection(wrapper).text())).toContain(noAccountSentence)
    expect(paymentsSection(wrapper).findAll('a').map((a) => a.text())).not.toContain('Ir para Pagamento')
  })

  it('reads the same when Asaas is off on the server', async () => {
    serveCharges(null)
    const { wrapper } = await openOrder(storeOrder())

    expect(plain(paymentsSection(wrapper).text())).toContain(noAccountSentence)
  })

  it('keeps "Anular" on a payment recorded by hand before ADR 0048', async () => {
    serveCharges([])
    const hand = { ...onlinePayment, method: 'pix' as const, recordedBy: { id: '0190f3c4-5e1a-7b2c-8d3e-000000002001', name: 'Ana Souza' } }
    const { wrapper } = await openOrder(newOrderState(orderAsOwner(encomendaMontagem, 'confirmado', { origin: 'store', onlineOnly: true, payments: [hand], paid: brl(30000) })))

    expect(button(paymentsSection(wrapper), 'Anular').exists()).toBe(true)
    expect(paymentsSection(wrapper).findAll('button').map((b) => b.text())).not.toContain('Registrar pagamento')
  })
})

describe('an order made by the team', () => {
  it('keeps "Registrar pagamento" and "Cobrar pelo Asaas", with no sentence about the store page', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado', { origin: 'admin', onlineOnly: false })), 'admin')

    const payments = paymentsSection(wrapper)
    expect(button(payments, 'Registrar pagamento').exists()).toBe(true)
    expect(button(payments, 'Cobrar pelo Asaas').exists()).toBe(true)
    expect(plain(payments.text())).not.toContain('pago só pelo Asaas')
  })

  it('says the refusal of an old screen: a store page order paid by hand (online_payment_only)', async () => {
    serveCharges([])
    const state = newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado', { origin: 'admin' }))
    state.answers.payment = () => orderProblem('online_payment_only')
    const { wrapper } = await openOrder(state, 'admin')

    await button(wrapper, 'Registrar pagamento').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Registrar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas.')
  })
})

describe('a saldo under the online minimum', () => {
  const small = { balanceDue: brl(300), depositOwed: brl(0), paid: brl(129690) }
  const sentence = 'O saldo de R$ 3,00 fica abaixo do mínimo para pagamento online (R$ 5,00).'
  const way = 'Para fechar o pedido, dê esse valor como desconto em Alterar pedido.'

  it('turns "Cobrar pelo Asaas" off with the reason, and the way out for the Dono and the Admin', async () => {
    serveCharges([])
    for (const role of ['owner', 'admin'] as const) {
      const { wrapper } = await openOrder(storeOrder(small), role)

      const payments = paymentsSection(wrapper)
      expect(button(payments, 'Cobrar pelo Asaas').attributes('disabled')).toBeDefined()
      expect(plain(payments.text())).toContain(sentence)
      expect(plain(payments.text())).toContain(way)
      // The button is described by the sentences that explain why it is off.
      const described = (button(payments, 'Cobrar pelo Asaas').attributes('aria-describedby') ?? '').split(' ')
      expect(described).toHaveLength(2)
      expect(described.map((id) => plain(payments.get(`[id="${id}"]`).text()))).toEqual([sentence, way])
      wrapper.unmount()
    }
  })

  it('gives the Funcionário the reason only, since a discount is not theirs to give', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(storeOrder(small), 'staff')

    expect(plain(paymentsSection(wrapper).text())).toContain(sentence)
    expect(plain(paymentsSection(wrapper).text())).not.toContain(way)
    expect((button(paymentsSection(wrapper), 'Cobrar pelo Asaas').attributes('aria-describedby') ?? '').split(' ')).toHaveLength(1)
  })

  it('leaves a saldo that reaches the minimum alone', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(storeOrder({ balanceDue: brl(500) }))

    expect(button(paymentsSection(wrapper), 'Cobrar pelo Asaas').attributes('disabled')).toBeUndefined()
    expect(plain(paymentsSection(wrapper).text())).not.toContain('fica abaixo do mínimo')
  })

  it('does not apply to an order made by the team, which can be paid by hand', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado', { ...small, origin: 'admin', onlineOnly: false })))

    expect(plain(paymentsSection(wrapper).text())).not.toContain('fica abaixo do mínimo')
  })
})

describe('"Antecipação" under a card payment', () => {
  const cardCharge = (attemptOverrides: Parameters<typeof attempt>[0] = {}) =>
    charge({ id: chargeId, state: 'paid', attempts: [attempt({ id: attemptId, paymentId, method: 'card', installments: 3, ...attemptOverrides })] })
  const withPayment = (build: (overrides: Partial<Order>) => Order) => newOrderState(build({ origin: 'store', onlineOnly: true, payments: [onlinePayment], paid: brl(30000) }))

  it('shows "cerca de R$ {valor}" to the Dono, with "(estimado)" when the table priced it, and never who paid it', async () => {
    serveCharges([cardCharge({ anticipationCents: 4980, anticipationEstimated: true })])
    const { wrapper } = await openOrder(withPayment((o) => orderAsOwner(encomendaMontagem, 'confirmado', o)))

    const text = plain(paymentsSection(wrapper).text())
    expect(text).toContain('Antecipação: cerca de R$ 49,80 (estimado)')
    expect(text).not.toContain('paga pelo cliente')
  })

  it('drops "(estimado)" when Asaas gave the rate', async () => {
    serveCharges([cardCharge({ anticipationCents: 3980, anticipationEstimated: false })])
    const { wrapper } = await openOrder(withPayment((o) => orderAsOwner(encomendaMontagem, 'confirmado', o)))

    const text = plain(paymentsSection(wrapper).text())
    expect(text).toContain('Antecipação: cerca de R$ 39,80')
    expect(text).not.toContain('(estimado)')
  })

  it('has no such line for a Pix, a card made with the anticipation off, or any role the API leaves it out for', async () => {
    serveCharges([cardCharge()])
    const { wrapper } = await openOrder(withPayment((o) => orderAsOwner(encomendaMontagem, 'confirmado', o)), 'admin')

    expect(plain(paymentsSection(wrapper).text())).not.toContain('Antecipação')
  })
})

describe('"Liberar sem o pagamento"', () => {
  it('words the dialog as ADR 0048 changed it', async () => {
    serveCharges([])
    const state = newOrderState(orderAsOwner(encomendaMontagem, 'aguardando_sinal', { origin: 'store', onlineOnly: true, checkout: { state: 'awaiting', kind: 'deposit', expiresAt: '2026-12-06T15:00:00Z', amount: brl(64995) } }))
    const { wrapper } = await openOrder(state)

    await button(wrapper, 'Liberar sem o pagamento').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Liberar sem o pagamento? O pedido entra na fila agora, e o cliente paga depois pelo link do pedido, por Pix ou cartão.')
  })
})
