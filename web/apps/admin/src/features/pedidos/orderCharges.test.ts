import type { ChargeAttempt, HistoryEntry, Order, OrderCharge, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { brl, encomendaMontagem, orderAsAdmin, orderAsOwner } from '../../testing/orders'
import { attempt, charge } from '../../testing/payments'
import { waitFor } from '../../testing/waits'
import { newOrderState, type OrderState, serveOrder } from './testkit'

// "Cobranças" in "Pagamentos" of the order screen (ADR 0039): the list, "Cobrar
// pelo Asaas", "Cancelar cobrança", "Devolver pelo Asaas", the online payments
// of the payments table, the notices and the history.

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
const paymentId = '0190f3c4-5e1a-7b2c-8d3e-000000005001'
const secondPaymentId = '0190f3c4-5e1a-7b2c-8d3e-000000005002'
const chargeId = '0190f3c4-5e1a-7b2c-8d3e-000000008001'
const attemptId = '0190f3c4-5e1a-7b2c-8d3e-000000008101'

const recordedBy = { id: '0190f3c4-5e1a-7b2c-8d3e-000000002001', name: 'Ana Souza' }
const manualPayment = { id: secondPaymentId, kind: 'deposit' as const, amount: brl(10000), method: 'dinheiro' as const, recordedBy, recordedAt: '2026-11-28T12:00:00Z' }
const onlinePayment = (overrides: Partial<Order['payments'][number]> = {}) => ({ ...manualPayment, id: paymentId, amount: brl(30000), method: 'pix' as const, recordedBy: { id: '', name: '' }, ...overrides })

interface Served {
  charges: OrderCharge[]
  /** posts are the writes the screen sent: path, body and Idempotency-Key. */
  posts: { path: string; body: unknown; key: string | null }[]
}

/**
 * serveCharges answers the Cobranças list with whether the account is approved
 * and the online minimum (the list carries both for every role, so the screen
 * never reads the owner's account); a null list leaves the server with Asaas off (404).
 */
function serveCharges(list: OrderCharge[] | null, gate: { approved?: boolean; minimum?: ReturnType<typeof brl> } = {}): Served {
  const served: Served = { charges: list ?? [], posts: [] }
  if (list === null) return served
  server.use(
    http.get('*/api/v1/admin/orders/:id/charges', () => HttpResponse.json({ items: served.charges, approved: gate.approved ?? true, minimum: gate.minimum ?? brl(500) })),
    http.post('*/api/v1/admin/orders/:id/charges', async ({ request }) => {
      served.posts.push({ path: 'create', body: await request.json(), key: request.headers.get('Idempotency-Key') })
      return HttpResponse.json(charge({ id: chargeId }), { status: 201 })
    }),
    http.post('*/api/v1/admin/orders/:id/charges/:chargeId/cancel', async ({ request }) => {
      served.posts.push({ path: 'cancel', body: await request.json(), key: null })
      return HttpResponse.json(charge({ state: 'cancelled' }))
    }),
    http.post('*/api/v1/admin/orders/:id/charges/:chargeId/tracking-link', ({ params }) => {
      served.posts.push({ path: `link:${String(params.chargeId)}`, body: null, key: null })
      return HttpResponse.json({ trackingUrl: 'https://altarpm.encomendo.com.br/p/novo', whatsappUrl: 'https://wa.me/5592991234567?text=cobranca' })
    }),
    http.post('*/api/v1/admin/orders/:id/charges/:chargeId/refund', async ({ request }) => {
      served.posts.push({ path: 'refund', body: await request.json(), key: request.headers.get('Idempotency-Key') })
      return HttpResponse.json(charge())
    }),
  )
  return served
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

const asAdmin = (status = 'aguardando_sinal', overrides: Partial<Order> = {}) => newOrderState(orderAsAdmin(encomendaMontagem, status, overrides))
const asOwner = (status = 'aguardando_sinal', overrides: Partial<Order> = {}) => newOrderState(orderAsOwner(encomendaMontagem, status, overrides))

const section = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Cobranças"]')
const paymentsSection = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Pagamentos"]')

/** paid is a Cobrança that took a Pix of R$ 300,00 and became an order payment. */
const paid = (overrides: Partial<OrderCharge> = {}, attemptOverrides: Partial<ChargeAttempt> = {}) =>
  charge({ id: chargeId, state: 'paid', attempts: [attempt({ id: attemptId, paymentId, ...attemptOverrides })], ...overrides })

describe('Pagamentos when the server has Asaas off', () => {
  it('shows no Cobranças and no "Cobrar pelo Asaas", and keeps "Anular"', async () => {
    serveCharges(null)
    const { wrapper } = await openOrder(asOwner('confirmado', { payments: [manualPayment], paid: brl(10000), balanceDue: brl(119990) }))

    expect(wrapper.find('section[aria-label="Cobranças"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Cobrar pelo Asaas')
    expect(button(paymentsSection(wrapper), 'Anular').exists()).toBe(true)
  })
})

describe('"Cobrar pelo Asaas"', () => {
  it.each(['owner', 'admin', 'staff'] as const)('is offered to the %s when something is due', async (role) => {
    serveCharges([])
    const { wrapper } = await openOrder(asAdmin(), role)

    expect(section(wrapper).get('h3').text()).toBe('Cobranças')
    expect(button(section(wrapper), 'Cobrar pelo Asaas').exists()).toBe(true)
  })

  it('is not offered to the Visualizador, who still reads the list', async () => {
    serveCharges([charge()])
    const { wrapper } = await openOrder(asAdmin(), 'viewer')

    expect(section(wrapper).findAll('tbody tr')).toHaveLength(1)
    expect(section(wrapper).findAll('button').map((b) => b.text())).toEqual([])
  })

  it('is not offered when nothing is due', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(asAdmin('confirmado', { balanceDue: brl(0), depositOwed: brl(0), paid: brl(129990) }))

    expect(wrapper.find('section[aria-label="Cobranças"]').exists()).toBe(false)
  })

  it('is not offered on an order already handed over', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(asAdmin('entregue'))

    expect(wrapper.text()).not.toContain('Cobrar pelo Asaas')
  })

  it.each(['owner', 'admin', 'staff'] as const)('is not offered to the %s while the account is not approved, which the list says', async (role) => {
    serveCharges([], { approved: false })
    const { wrapper } = await openOrder(asAdmin(), role)

    expect(wrapper.text()).not.toContain('Cobrar pelo Asaas')
  })

  it('never reads the owner\'s account: the list carries what the gate needs', async () => {
    serveCharges([])
    let read = false
    server.use(
      http.get('*/api/v1/admin/payments/account', () => {
        read = true
        return HttpResponse.json({})
      }),
    )
    await openOrder(asOwner())

    expect(read).toBe(false)
  })

  it('offers the sinal still owed and the saldo, with the amounts of the order, and the 3-day hint', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(asAdmin('aguardando_sinal', { depositOwed: brl(40000), balanceDue: brl(129990) }))

    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Cobrar pelo Asaas')
    expect(dialog.get('legend').text()).toBe('O que cobrar')
    expect(dialog.findAll('label').map((label) => plain(label.text()))).toEqual(['Sinal: R$ 400,00', 'Saldo: R$ 1.299,90'])
    expect((field(dialog, 'Sinal: R$\u00a0400,00').element as HTMLInputElement).checked).toBe(true)
    expect(dialog.text()).toContain('O link vale por 3 dias.')
    expect(button(dialog, 'Criar cobrança').attributes('type')).toBe('submit')
  })

  it('offers only the saldo once the sinal is paid', async () => {
    serveCharges([])
    const { wrapper } = await openOrder(asAdmin('confirmado', { depositOwed: brl(0), depositPaid: true, paid: brl(64995), balanceDue: brl(64995) }))

    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')

    expect(wrapper.get('[role=dialog]').findAll('label').map((label) => plain(label.text()))).toEqual(['Saldo: R$ 649,95'])
  })

  it('creates the Cobrança with one Idempotency-Key, then says "Cobrança criada." with "Enviar pelo WhatsApp"', async () => {
    const served = serveCharges([])
    const { wrapper } = await openOrder(asAdmin())
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')
    const dialog = wrapper.get('[role=dialog]')

    await field(dialog, 'Saldo: R$\u00a01.299,90').setValue(true)
    await dialog.get('form').trigger('submit')
    await waitFor(() => expect(wrapper.find('[role=dialog] [role=status]').exists()).toBe(true))

    expect(served.posts).toHaveLength(1)
    expect(served.posts[0]?.body).toEqual({ kind: 'balance' })
    expect(served.posts[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(wrapper.get('[role=dialog] [role=status]').text()).toBe('Cobrança criada.')
    expect(button(wrapper.get('[role=dialog]'), 'Enviar pelo WhatsApp').exists()).toBe(true)
  })

  it('asks the Cobrança\'s own link route, opens the wa.me message it answers, and closes', async () => {
    const served = serveCharges([])
    const state = asAdmin()
    const { wrapper } = await openOrder(state)
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await waitFor(() => expect(wrapper.find('[role=dialog] [role=status]').exists()).toBe(true))

    await button(wrapper.get('[role=dialog]'), 'Enviar pelo WhatsApp').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))

    expect(served.posts.map((post) => post.path)).toEqual(['create', `link:${chargeId}`])
    expect(state.calls.tracking ?? []).toHaveLength(0)
    expect(window.open).toHaveBeenCalledWith('https://wa.me/5592991234567?text=cobranca', '_blank', 'noopener')
    expect(wrapper.get('.notice [role=status]').text()).toBe('Link de acompanhamento criado.')
  })

  it('keeps the dialog open with the refusal when the Cobrança is no longer open', async () => {
    serveCharges([])
    server.use(http.post('*/api/v1/admin/orders/:id/charges/:chargeId/tracking-link', () => problem(409, 'charge_not_open', 'Cobrança')))
    const { wrapper } = await openOrder(asAdmin())
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await waitFor(() => expect(wrapper.find('[role=dialog] [role=status]').exists()).toBe(true))

    await button(wrapper.get('[role=dialog]'), 'Enviar pelo WhatsApp').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Esta cobrança já não está aberta. Recarregue para ver a situação.')
    expect(window.open).not.toHaveBeenCalled()
  })

  it('keeps its key on a retry of the same cobrança, and makes a new one for the next', async () => {
    let attempts = 0
    const keys: (string | null)[] = []
    serveCharges([])
    server.use(
      http.post('*/api/v1/admin/orders/:id/charges', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        attempts += 1
        return attempts === 1 ? problem(503, 'provider_unavailable', 'Servidor') : HttpResponse.json(charge({ id: chargeId }), { status: 201 })
      }),
    )
    const { wrapper } = await openOrder(asAdmin())
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')

    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Não foi possível falar com o Asaas agora. Tente de novo em instantes.')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(keys).toHaveLength(2)
    expect(keys[0]).toBe(keys[1])
  })

  it.each([
    ['the server refusing an amount below the minimum', 400, 'below_minimum', 'Pagamentos online a partir de R$ 5,00.', 'Pagamentos online a partir de R$ 5,00.'],
    ['an account not approved', 409, 'account_not_approved', 'Conta', 'A conta no Asaas ainda não foi aprovada.'],
    ['nothing left to charge', 409, 'nothing_to_charge', 'Nada', 'O pedido não tem mais nada a cobrar disso. Recarregue para ver a situação.'],
    ['a closed order', 409, 'online_payment_off', 'Fechado', 'Este pedido não aceita mais pagamento online.'],
    ['Asaas down', 503, 'provider_unavailable', 'Servidor', 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
  ])('shows the sentence for %s in the dialog', async (_name, status, code, title, shown) => {
    serveCharges([])
    server.use(http.post('*/api/v1/admin/orders/:id/charges', () => problem(status, code, title)))
    const { wrapper } = await openOrder(asAdmin())
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')

    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe(shown)
    expect(wrapper.find('[role=dialog] form').exists()).toBe(true)
  })

  it.each(['owner', 'admin', 'staff'] as const)('disables "Criar cobrança" with the reason for the %s when the amount is below the minimum the list carries', async (role) => {
    serveCharges([], { minimum: brl(500) })
    const { wrapper } = await openOrder(asAdmin('aguardando_sinal', { depositOwed: brl(300), balanceDue: brl(129990) }), role)
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')
    const dialog = wrapper.get('[role=dialog]')

    await waitFor(() => expect(plain(dialog.text())).toContain('Pagamentos online a partir de R$ 5,00.'))
    expect(button(dialog, 'Criar cobrança').attributes('disabled')).toBeDefined()
    await field(dialog, 'Saldo: R$\u00a01.299,90').setValue(true)
    expect(plain(dialog.text())).not.toContain('Pagamentos online a partir de')
    expect(button(dialog, 'Criar cobrança').attributes('disabled')).toBeUndefined()
  })

  it('closes with "Voltar" without creating anything', async () => {
    const served = serveCharges([])
    const { wrapper } = await openOrder(asAdmin())
    await button(section(wrapper), 'Cobrar pelo Asaas').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(served.posts).toEqual([])
  })
})

describe('the list of Cobranças', () => {
  it('shows when it was made, what for, how much and its state in icon and word', async () => {
    serveCharges([
      charge({ id: 'c1', kind: 'deposit', amount: brl(30000), state: 'open' }),
      charge({ id: 'c2', kind: 'balance', amount: brl(70000), state: 'paid' }),
      charge({ id: 'c3', state: 'cancelled' }),
      charge({ id: 'c4', state: 'refunded' }),
      charge({ id: 'c5', state: 'contested' }),
      charge({ id: 'c6', state: 'to_refund', needsRefund: true, attempts: [attempt({ state: 'to_refund', paymentId: null })] }),
      charge({ id: 'c7', state: 'expired' }),
    ])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    const table = section(wrapper).get('table')
    expect(table.findAll('th').map((th) => th.text())).toEqual(['Criada em', 'O quê', 'Valor', 'Situação', 'O que foi feito', 'Ações'])
    const rows = table.findAll('tbody tr')
    expect(plain(rows[0]?.text() ?? '')).toContain('02/12/2026')
    expect(plain(rows[0]?.text() ?? '')).toContain('Sinal')
    expect(plain(rows[0]?.text() ?? '')).toContain('R$ 300,00')
    expect(plain(rows[1]?.text() ?? '')).toContain('Saldo')
    expect(rows.map((row) => row.get('.payment-tag').text())).toEqual(['Aberta', 'Paga', 'Cancelada', 'Devolvida', 'Contestada', 'A devolver', 'Expirada'])
    expect(rows.every((row) => row.find('.payment-tag svg').exists())).toBe(true)
    expect(table.findAll('td').every((td) => td.attributes('data-label') !== undefined || td.classes().includes('enc-cards__actions'))).toBe(true)
  })

  it('shows the Taxa do Encomendo to the Dono, from the fee the API sent, and to nobody else', async () => {
    const withFee = paid({}, { fee: brl(300), feeRefunded: brl(0) })
    const withoutFee = paid({}, {})
    serveCharges([withFee])
    const owner = await openOrder(asOwner('confirmado'))
    expect(owner.wrapper.get('section[aria-label="Cobranças"] thead').text()).toContain('Taxa do Encomendo')
    expect(plain(owner.wrapper.get('section[aria-label="Cobranças"] tbody').text())).toContain('R$ 3,00')
    owner.wrapper.unmount()

    serveCharges([withoutFee])
    const admin = await openOrder(asAdmin('confirmado'), 'admin')
    expect(admin.wrapper.get('section[aria-label="Cobranças"] thead').text()).not.toContain('Taxa do Encomendo')
  })

  it('offers "Cancelar cobrança" only on an open one, to who writes orders', async () => {
    serveCharges([charge({ id: 'c1', state: 'open' }), charge({ id: 'c2', state: 'paid' })])
    const writer = await openOrder(asAdmin('confirmado'), 'staff')
    expect(writer.wrapper.findAll('button').filter((b) => b.text() === 'Cancelar cobrança')).toHaveLength(1)
    writer.wrapper.unmount()

    serveCharges([charge({ id: 'c1', state: 'open' })])
    const viewer = await openOrder(asAdmin('confirmado'), 'viewer')
    expect(viewer.wrapper.findAll('button').map((b) => b.text())).not.toContain('Cancelar cobrança')
  })

  it('offers "Enviar pelo WhatsApp" on an open one, and opens the message the API makes for that Cobrança', async () => {
    const served = serveCharges([charge({ id: chargeId, state: 'open' })])
    const state = asAdmin('confirmado')
    const { wrapper } = await openOrder(state, 'staff')

    await button(section(wrapper), 'Enviar pelo WhatsApp').trigger('click')
    await waitFor(() => expect(window.open).toHaveBeenCalled())

    expect(served.posts.map((post) => post.path)).toEqual([`link:${chargeId}`])
    expect(window.open).toHaveBeenCalledWith('https://wa.me/5592991234567?text=cobranca', '_blank', 'noopener')
    expect(wrapper.get('.notice [role=status]').text()).toBe('Link de acompanhamento criado.')
  })

  it('offers it on an open one only, and not to the Visualizador', async () => {
    serveCharges([charge({ id: 'c1', state: 'open' }), charge({ id: 'c2', state: 'paid' })])
    const writer = await openOrder(asAdmin('confirmado'), 'staff')
    expect(writer.wrapper.findAll('button').filter((b) => b.text() === 'Enviar pelo WhatsApp')).toHaveLength(1)
    writer.wrapper.unmount()

    serveCharges([charge({ id: 'c1', state: 'open' })])
    const viewer = await openOrder(asAdmin('confirmado'), 'viewer')
    expect(viewer.wrapper.findAll('button').map((b) => b.text())).not.toContain('Enviar pelo WhatsApp')
  })

  it('says "Expirada" and offers "Criar outra cobrança", which opens the same dialog', async () => {
    serveCharges([charge({ state: 'expired' })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(section(wrapper).get('.payment-tag').text()).toBe('Expirada')
    await button(section(wrapper), 'Criar outra cobrança').trigger('click')

    expect(wrapper.get('[role=dialog] h2').text()).toBe('Cobrar pelo Asaas')
  })
})

describe('what was done to a Cobrança', () => {
  const ana = { id: recordedBy.id, name: 'Ana' }
  const at = '2026-12-02T15:00:00Z'
  const eventsOf = (wrapper: VueWrapper) => section(wrapper).findAll('ul.events li').map((li) => plain(li.text()))

  it('lists the lines of the design document: made, cancelled by a person, cancelled by the system, a refund asked', async () => {
    serveCharges([
      charge({ id: 'c1', state: 'cancelled', events: [{ kind: 'created', at, by: ana, amount: brl(30000) }, { kind: 'cancelled', at, by: ana, amount: brl(30000) }] }),
      charge({ id: 'c2', state: 'cancelled', events: [{ kind: 'created', at, by: ana, amount: brl(70000) }, { kind: 'cancelled', at, by: null, amount: brl(70000) }] }),
      charge({ id: 'c3', state: 'paid', events: [{ kind: 'created', at, by: ana, amount: brl(5000) }, { kind: 'refund_requested', at, by: ana, amount: brl(2000) }] }),
    ])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(eventsOf(wrapper)).toEqual([
      'Ana criou uma cobrança de R$ 300,00',
      'Ana cancelou a cobrança de R$ 300,00',
      'Ana criou uma cobrança de R$ 700,00',
      'O sistema cancelou a cobrança de R$ 700,00 (o pedido mudou)',
      'Ana criou uma cobrança de R$ 50,00',
      'Ana pediu a devolução de R$ 20,00',
    ])
  })

  it('says "Alguém da equipe" for a person who left the team, whose name the API sends empty', async () => {
    serveCharges([charge({ events: [{ kind: 'created', at, by: { id: recordedBy.id, name: '' }, amount: brl(30000) }] })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(eventsOf(wrapper)).toEqual(['Alguém da equipe criou uma cobrança de R$ 300,00'])
  })

  it('shows no lines for a Cobrança the client made, which has no event', async () => {
    serveCharges([charge({ origin: 'store_page', createdBy: null, events: [] })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(eventsOf(wrapper)).toEqual([])
  })

  it('labels the column and every cell for the phone cards', async () => {
    serveCharges([charge({ events: [{ kind: 'created', at, by: ana, amount: brl(30000) }] })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(section(wrapper).findAll('th').map((th) => th.text())).toContain('O que foi feito')
    expect(section(wrapper).get('td[data-label="O que foi feito"]').text()).toContain('Ana criou uma cobrança')
  })
})

describe('"Cancelar cobrança"', () => {
  it('asks "Cancelar a cobrança de {valor}? O link para de funcionar." and cancels', async () => {
    const served = serveCharges([charge({ id: chargeId, amount: brl(30000) })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    await button(section(wrapper), 'Cancelar cobrança').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(plain(dialog.text())).toContain('Cancelar a cobrança de R$ 300,00? O link para de funcionar.')
    await button(dialog, 'Cancelar cobrança').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))

    expect(served.posts.map((post) => post.path)).toEqual(['cancel'])
    expect(plain(section(wrapper).get('[role=status]').text())).toBe('Cobrança de R$ 300,00 cancelada.')
  })

  it('"Voltar" leaves it as it was', async () => {
    const served = serveCharges([charge({ id: chargeId })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))
    await button(section(wrapper), 'Cancelar cobrança').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(served.posts).toEqual([])
  })

  it.each([
    ['a Cobrança no longer open', 409, 'charge_not_open', 'Esta cobrança já não está aberta. Recarregue para ver a situação.'],
    ['one paid meanwhile', 409, 'charge_already_paid', 'Esta cobrança acabou de ser paga. O pagamento é registrado no pedido.'],
    ['Asaas down', 503, 'provider_unavailable', 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
  ])('shows the sentence for %s', async (_name, status, code, shown) => {
    serveCharges([charge({ id: chargeId })])
    server.use(http.post('*/api/v1/admin/orders/:id/charges/:chargeId/cancel', () => problem(status, code, 'Servidor')))
    const { wrapper } = await openOrder(asAdmin('confirmado'))
    await button(section(wrapper), 'Cancelar cobrança').trigger('click')

    await button(wrapper.get('[role=dialog]'), 'Cancelar cobrança').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe(shown)
  })
})

describe('an online payment in the payments table', () => {
  const orderWith = (payments: Order['payments'], overrides: Partial<Order> = {}) => asOwner('confirmado', { payments, paid: brl(30000), balanceDue: brl(99990), ...overrides })

  it('says "Pix (Asaas)", is recorded by the system and cannot be voided', async () => {
    serveCharges([paid()])
    const { wrapper } = await openOrder(orderWith([onlinePayment()]))

    const row = paymentsSection(wrapper).get('table:not([aria-label="Cobranças"]) tbody tr')
    expect(row.text()).toContain('Pix (Asaas)')
    expect(row.text()).toContain('O sistema')
    expect(row.findAll('button').map((b) => b.text())).not.toContain('Anular')
  })

  it('says "Cartão de crédito (Asaas) 3x" and the card surcharge the client paid', async () => {
    serveCharges([paid({}, { method: 'card', installments: 3, cardSurcharge: brl(1560), total: brl(31560) })])
    const { wrapper } = await openOrder(orderWith([onlinePayment({ method: 'cartao_credito' })]))

    const row = paymentsSection(wrapper).get('table:not([aria-label="Cobranças"]) tbody tr')
    expect(plain(row.text())).toContain('Cartão de crédito (Asaas) 3x')
    expect(plain(row.text())).toContain('Acréscimo do cartão: R$ 15,60')
  })

  it('does not say "3x" for a card in one payment, and shows no surcharge when there is none', async () => {
    serveCharges([paid({}, { method: 'card', installments: 1 })])
    const { wrapper } = await openOrder(orderWith([onlinePayment({ method: 'cartao_credito' })]))

    const row = paymentsSection(wrapper).get('table:not([aria-label="Cobranças"]) tbody tr')
    expect(row.text()).toContain('Cartão de crédito (Asaas)')
    expect(row.text()).not.toContain('1x')
    expect(row.text()).not.toContain('Acréscimo')
  })

  it('keeps "Anular" for a payment recorded by hand, beside the online one', async () => {
    serveCharges([paid()])
    const { wrapper } = await openOrder(orderWith([onlinePayment(), manualPayment]))

    const rows = paymentsSection(wrapper).findAll('table:not([aria-label="Cobranças"]) tbody tr')
    expect(rows[0]?.text()).not.toContain('Anular')
    expect(rows[1]?.text()).toContain('Anular')
    expect(rows[1]?.text()).toContain('Dinheiro')
    expect(rows[1]?.text()).toContain('Ana Souza')
  })

  it('shows "Devolvido R$ {valor}" on a payment partly given back', async () => {
    serveCharges([paid({}, { state: 'partially_refunded', refunded: brl(5000) })])
    const { wrapper } = await openOrder(orderWith([onlinePayment({ amount: brl(25000) })]))

    expect(plain(paymentsSection(wrapper).get('table:not([aria-label="Cobranças"]) tbody tr').text())).toContain('Devolvido R$ 50,00')
  })

  it('offers "Devolver pelo Asaas" to the Dono only', async () => {
    serveCharges([paid()])
    const owner = await openOrder(orderWith([onlinePayment()]))
    expect(button(paymentsSection(owner.wrapper).get('table:not([aria-label="Cobranças"])'), 'Devolver pelo Asaas').exists()).toBe(true)
    owner.wrapper.unmount()

    serveCharges([paid()])
    const admin = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado', { payments: [onlinePayment()], paid: brl(30000) })), 'admin')
    expect(admin.wrapper.findAll('button').map((b) => b.text())).not.toContain('Devolver pelo Asaas')
  })
})

describe('"Devolver pelo Asaas"', () => {
  async function openRefund(state: OrderState, charges: OrderCharge[] = [paid()]) {
    const served = serveCharges(charges)
    const app = await openOrder(state)
    await button(paymentsSection(app.wrapper).get('table:not([aria-label="Cobranças"])'), 'Devolver pelo Asaas').trigger('click')
    return { ...app, served, dialog: app.wrapper.get('[role=dialog]') }
  }
  const state = (overrides: Partial<Order> = {}) => asOwner('confirmado', { payments: [onlinePayment()], paid: brl(30000), balanceDue: brl(99990), ...overrides })
  const value = (dialog: VueWrapper | ReturnType<VueWrapper['get']>) => (field(dialog, 'Valor').element as HTMLInputElement).value

  it('is filled with the whole payment, with "Até R$ {máximo}." and the total refund line', async () => {
    const { dialog } = await openRefund(state())

    expect(dialog.get('h2').text()).toBe('Devolver pelo Asaas')
    expect(value(dialog)).toBe('300,00')
    expect(plain(dialog.text())).toContain('Até R$ 300,00.')
    expect(dialog.text()).toContain('Devolução total: o pagamento é anulado quando o Asaas confirmar.')
  })

  it('is filled with the order\'s "Valor a devolver" when it has one', async () => {
    const { dialog } = await openRefund(state({ refundDue: brl(8000) }))

    expect(value(dialog)).toBe('80,00')
    expect(plain(dialog.text())).toContain('Devolução parcial: o pagamento passa a contar R$ 220,00.')
  })

  it('follows the amount typed: a partial refund says what the payment will count', async () => {
    const { dialog } = await openRefund(state())

    await field(dialog, 'Valor').setValue('100,00')
    expect(plain(dialog.text())).toContain('Devolução parcial: o pagamento passa a contar R$ 200,00.')
    await field(dialog, 'Valor').setValue('300,00')
    expect(dialog.text()).toContain('Devolução total')
  })

  it('sends the amount in cents with an Idempotency-Key, then says "Devolução pedida ao Asaas."', async () => {
    const { wrapper, dialog, served } = await openRefund(state())

    await field(dialog, 'Valor').setValue('100,50')
    await dialog.get('form').trigger('submit')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))

    expect(served.posts).toHaveLength(1)
    expect(served.posts[0]?.body).toEqual({ attemptId, amountCents: 10050 })
    expect(served.posts[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(section(wrapper).get('[role=status]').text()).toBe('Devolução pedida ao Asaas.')
  })

  it('checks the amount before sending: above zero, and not above what can go back', async () => {
    const { dialog, served } = await openRefund(state())

    await field(dialog, 'Valor').setValue('0')
    await dialog.get('form').trigger('submit')
    expect(dialog.text()).toContain('Informe um valor maior que zero.')
    await field(dialog, 'Valor').setValue('300,01')
    await dialog.get('form').trigger('submit')
    expect(plain(dialog.text())).toContain('O valor passa do que pode ser devolvido (R$ 300,00).')
    expect(served.posts).toEqual([])
  })

  it('fixes the amount for a card in installments, with "só devolução total", and sends none', async () => {
    const { dialog, served } = await openRefund(state(), [paid({}, { method: 'card', installments: 3, refundWholeOnly: true })])

    expect(value(dialog)).toBe('300,00')
    expect(field(dialog, 'Valor').attributes('disabled')).toBeDefined()
    expect(dialog.text()).toContain('Cartão parcelado: só devolução total.')
    expect(dialog.text()).toContain('Devolução total: o pagamento é anulado quando o Asaas confirmar.')
    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(served.posts[0]?.body).toEqual({ attemptId })
  })

  it('takes the most that can go back from the attempt, not from the payment', async () => {
    const { dialog, served } = await openRefund(state(), [paid({}, { refundable: brl(12000), refunded: brl(18000), state: 'partially_refunded' })])

    expect(value(dialog)).toBe('120,00')
    expect(plain(dialog.text())).toContain('Até R$ 120,00.')
    await field(dialog, 'Valor').setValue('120,01')
    await dialog.get('form').trigger('submit')
    expect(plain(dialog.text())).toContain('O valor passa do que pode ser devolvido (R$ 120,00).')
    expect(served.posts).toEqual([])
  })

  it('fixes the amount at what the attempt says can go back when the API says whole only, whatever the card', async () => {
    const { dialog } = await openRefund(state(), [paid({}, { method: 'pix', refundWholeOnly: true, refundable: brl(25000) })])

    expect(value(dialog)).toBe('250,00')
    expect(field(dialog, 'Valor').attributes('disabled')).toBeDefined()
    expect(dialog.text()).toContain('Cartão parcelado: só devolução total.')
  })

  it('lets the amount change for a card in installments the API does not mark whole only', async () => {
    const { dialog } = await openRefund(state(), [paid({}, { method: 'card', installments: 3, refundWholeOnly: false })])

    expect(field(dialog, 'Valor').attributes('disabled')).toBeUndefined()
  })

  it('shows the server\'s sentence for an amount it refuses', async () => {
    const { wrapper, dialog } = await openRefund(state())
    server.use(
      http.post('*/api/v1/admin/orders/:id/charges/:chargeId/refund', () =>
        HttpResponse.json(
          { status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'amountCents', message: 'O valor passa do que pode ser devolvido (R$ 250,00).' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('O valor passa do que pode ser devolvido (R$ 250,00).')
  })

  it.each([
    ['a payment holding no money', 409, 'charge_state', 'Este pagamento não tem valor a devolver. Recarregue para ver a situação.'],
    ['Asaas down', 503, 'provider_unavailable', 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'],
  ])('shows the sentence for %s', async (_name, status, code, shown) => {
    const { wrapper, dialog } = await openRefund(state())
    server.use(http.post('*/api/v1/admin/orders/:id/charges/:chargeId/refund', () => problem(status, code, 'Servidor')))

    await dialog.get('form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe(shown)
  })
})

describe('the notices "A devolver" and "Contestada"', () => {
  const toRefundCharge = charge({ id: chargeId, state: 'to_refund', needsRefund: true, attempts: [attempt({ id: attemptId, state: 'to_refund', paymentId: null, amount: brl(5000), refundable: brl(5000), refundWholeOnly: true })] })

  it('says "A devolver" with the amount, and the Dono gives it back from there', async () => {
    const served = serveCharges([toRefundCharge])
    const { wrapper } = await openOrder(asOwner('confirmado'))

    expect(plain(section(wrapper).get('[role=status]').text())).toContain('Pagamento online de R$ 50,00 acima do que falta. Devolva pelo Asaas.')
    await button(section(wrapper), 'Devolver pelo Asaas').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect((field(dialog, 'Valor').element as HTMLInputElement).value).toBe('50,00')
    await dialog.get('form').trigger('submit')
    await waitFor(() => expect(served.posts).toHaveLength(1))

    expect(served.posts[0]?.body).toEqual({ attemptId })
  })

  it('shows the notice without the button to anyone but the Dono', async () => {
    serveCharges([toRefundCharge])
    const { wrapper } = await openOrder(asAdmin('confirmado'), 'admin')

    expect(plain(section(wrapper).text())).toContain('Pagamento online de R$ 50,00 acima do que falta. Devolva pelo Asaas.')
    expect(section(wrapper).findAll('button').map((b) => b.text())).not.toContain('Devolver pelo Asaas')
  })

  it('says the client contested a card payment, and that Asaas will say the result', async () => {
    serveCharges([charge({ state: 'contested', attempts: [attempt({ state: 'contested', method: 'card', amount: brl(70000) })] })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    expect(plain(section(wrapper).text())).toContain('O cliente contestou o pagamento de R$ 700,00 no cartão. O Asaas avisa o resultado.')
  })
})

describe('cancelling an order with online payments', () => {
  async function openCancel(state: OrderState) {
    serveCharges([paid()])
    const app = await openOrder(state)
    await button(app.wrapper, 'Mais ações').trigger('click')
    await button(app.wrapper, 'Cancelar pedido').trigger('click')
    return app.wrapper.get('[role=dialog]')
  }

  it('says online payments are not given back on their own', async () => {
    const dialog = await openCancel(asOwner('confirmado', { payments: [onlinePayment()], paid: brl(30000) }))

    expect(dialog.text()).toContain('Os pagamentos online não são devolvidos sozinhos. Depois de cancelar, use Devolver pelo Asaas em cada um.')
    expect(dialog.text()).not.toContain('A devolução é feita fora do Encomendo.')
  })

  it('keeps the old sentence for payments recorded by hand', async () => {
    const dialog = await openCancel(asOwner('confirmado', { payments: [manualPayment], paid: brl(10000) }))

    expect(dialog.text()).toContain('Os pagamentos registrados continuam no pedido. A devolução é feita fora do Encomendo.')
  })
})

describe('the history', () => {
  const at = '2026-12-02T15:00:00Z'
  const entries: HistoryEntry[] = [
    { kind: 'released_no_deposit', at, by: null },
    { kind: 'payment', at, by: null, online: true, paymentId, paymentKind: 'deposit', paymentMethod: 'pix', amount: brl(30000) },
    { kind: 'payment', at, by: null, online: true, installments: 3, paymentId: secondPaymentId, paymentKind: 'balance', paymentMethod: 'cartao_credito', amount: brl(70000) },
    { kind: 'payment', at, by: { id: recordedBy.id, name: 'Ana' }, online: false, paymentId: '0190f3c4-5e1a-7b2c-8d3e-000000005003', paymentKind: 'deposit', paymentMethod: 'pix', amount: brl(1000) },
    { kind: 'payment_voided', at, by: null, online: true, amount: brl(30000), reason: 'Devolvido pelo Asaas' },
    { kind: 'payment_refunded', at, by: null, online: true, amount: brl(5000) },
  ]

  it('words the new entries from the entries themselves, with "Asaas" and the installments, and reads no Cobrança for it', async () => {
    // No Cobranças at all (Asaas off for the list): the entries alone say where a payment came from.
    serveCharges(null)
    const state = asOwner('confirmado')
    state.history = entries
    const { wrapper } = await openOrder(state)

    await wrapper.get('section[aria-label="Histórico"] button').trigger('click')

    const lines = wrapper.findAll('section[aria-label="Histórico"] li span:first-child').map((span) => plain(span.text()))
    expect(lines).toEqual([
      'Pedido sem sinal: liberado pelo sistema',
      'O sistema registrou o sinal de R$ 300,00 (Pix, Asaas)',
      'O sistema registrou o saldo de R$ 700,00 (Cartão de crédito, Asaas, 3x)',
      'Ana registrou o sinal de R$ 10,00 (Pix)',
      'O sistema anulou o pagamento de R$ 300,00: Devolvido pelo Asaas',
      'O sistema registrou a devolução de R$ 50,00 (Asaas)',
    ])
  })
})

describe('the phone layout', () => {
  it('keeps the list a table of cards with a caption for every cell, and buttons that keep their names', async () => {
    serveCharges([charge({ id: chargeId })])
    const { wrapper } = await openOrder(asAdmin('confirmado'))

    const table = section(wrapper).get('table')
    expect(table.classes()).toContain('enc-cards')
    expect(table.findAll('tbody td').filter((td) => !td.classes().includes('enc-cards__actions')).every((td) => (td.attributes('data-label') ?? '') !== '')).toBe(true)
    expect(button(section(wrapper), 'Cancelar cobrança').attributes('aria-label')).toBe('Cancelar a cobrança de R$ 300,00')
  })
})
