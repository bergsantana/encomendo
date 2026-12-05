import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { ApiError, createHttpClient } from './http'
import {
  acceptPaymentTerms,
  cancelOrderCharge,
  createOrderCharge,
  getPaymentAccount,
  listOrderCharges,
  listPaymentAttention,
  listPaymentFees,
  openPaymentAccount,
  refreshPaymentAccount,
  refundOrderCharge,
  sendChargeLink,
  setPaymentAnticipation,
  setPaymentAnticipationPayer,
  setPaymentInstallmentCost,
  unlinkPaymentAccount,
} from './payments'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const orderId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d01'
const chargeId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d02'
const account = { exists: false, approved: false, anticipation: false, anticipationAvailable: false, ownRates: false, termsAccepted: 0, termsCurrent: 1, termsLabel: '2026-12-02', needsTerms: false, minimum: { cents: 500, currency: 'BRL' } }

describe('payments', () => {
  it('reads the account, and a 404 with the switch off is an ApiError the screen reads as "not available"', async () => {
    server.use(http.get(`${base}/api/v1/admin/payments/account`, () => HttpResponse.json(account)))
    await expect(getPaymentAccount(client)).resolves.toEqual(account)

    server.use(http.get(`${base}/api/v1/admin/payments/account`, () => HttpResponse.json({ status: 404, code: 'not_found', title: 'Não encontrado' }, { status: 404, headers: { 'Content-Type': 'application/problem+json' } })))
    await expect(getPaymentAccount(client)).rejects.toMatchObject({ status: 404 })
  })

  it('unlinks the account with a DELETE and resolves on the empty 204', async () => {
    const seen: string[] = []
    server.use(
      http.delete(`${base}/api/v1/admin/payments/account`, ({ request }) => {
        seen.push(`${request.method} ${new URL(request.url).pathname} ${request.headers.get('Idempotency-Key') ?? 'no key'}`)
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await expect(unlinkPaymentAccount(client)).resolves.toBeUndefined()
    expect(seen).toEqual(['DELETE /api/v1/admin/payments/account no key'])
  })

  it('carries what is open, and the orders, with `account_in_use`', async () => {
    const openItems = [
      { kind: 'open_charges', count: 2 },
      { kind: 'webhook_events', count: 1 },
    ]
    const references = [{ id: orderId, name: 'P-0231' }]
    server.use(
      http.delete(`${base}/api/v1/admin/payments/account`, () =>
        HttpResponse.json(
          { status: 409, code: 'account_in_use', title: 'Não dá para desvincular agora.', openItems, references },
          { status: 409, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )

    const failure = await unlinkPaymentAccount(client).catch((error: unknown) => error)

    expect(failure).toBeInstanceOf(ApiError)
    expect(failure).toMatchObject({ status: 409, code: 'account_in_use', openItems, references })
  })

  it('keeps `openItems` empty on any other refusal', async () => {
    server.use(http.delete(`${base}/api/v1/admin/payments/account`, () => HttpResponse.json({ status: 404, code: 'payment_account_not_found', title: 'Sem conta' }, { status: 404, headers: { 'Content-Type': 'application/problem+json' } })))

    await expect(unlinkPaymentAccount(client)).rejects.toMatchObject({ status: 404, code: 'payment_account_not_found', openItems: [] })
  })

  it('opens the account, refreshes it and sets its options', async () => {
    const seen: { path: string; method: string; body: unknown }[] = []
    server.use(
      http.all(`${base}/api/v1/admin/payments/account*`, async ({ request }) => {
        seen.push({ path: new URL(request.url).pathname, method: request.method, body: await request.json().catch(() => null) })
        return HttpResponse.json(account)
      }),
    )

    await openPaymentAccount(client, { terms: 1, name: 'Ana', email: 'ana@loja.com', cpfCnpj: '123', mobilePhone: '92991234567', incomeCents: 500000, street: 'Rua A', number: '1', postalCode: '69000000' })
    await refreshPaymentAccount(client)
    await setPaymentAnticipation(client, true)
    await setPaymentInstallmentCost(client, 'client')
    await acceptPaymentTerms(client, 2)

    expect(seen.map((call) => `${call.method} ${call.path}`)).toEqual([
      'POST /api/v1/admin/payments/account',
      'POST /api/v1/admin/payments/account/refresh',
      'PUT /api/v1/admin/payments/account/anticipation',
      'PUT /api/v1/admin/payments/account/installment-cost',
      'POST /api/v1/admin/payments/account/terms',
    ])
    expect(seen[2]?.body).toEqual({ enabled: true })
    expect(seen[3]?.body).toEqual({ installmentCost: 'client' })
    expect(seen[4]?.body).toEqual({ version: 2 })
  })

  it('sets "Taxa de antecipação" with the action\'s Idempotency-Key', async () => {
    let seen: { key: string | null; body: unknown } | null = null
    server.use(
      http.put(`${base}/api/v1/admin/payments/account/anticipation-payer`, async ({ request }) => {
        seen = { key: request.headers.get('Idempotency-Key'), body: await request.json() }
        return HttpResponse.json(account)
      }),
    )

    await setPaymentAnticipationPayer(client, 'client', 'key-1')

    expect(seen).toEqual({ key: 'key-1', body: { payer: 'client' } })
  })

  it('reads the fees with the months asked, and the attention list', async () => {
    let months: string | null = 'unset'
    server.use(
      http.get(`${base}/api/v1/admin/payments/fees`, ({ request }) => {
        months = new URL(request.url).searchParams.get('months')
        return HttpResponse.json({ items: [] })
      }),
      http.get(`${base}/api/v1/admin/payments/attention`, () => HttpResponse.json({ items: [] })),
    )

    await listPaymentFees(client, 6)
    expect(months).toBe('6')
    await listPaymentFees(client)
    expect(months).toBeNull()
    await expect(listPaymentAttention(client)).resolves.toEqual({ items: [] })
  })

  it('lists, creates, cancels and refunds charges, sending an Idempotency-Key on the two that need one', async () => {
    const keys: Record<string, string | null> = {}
    server.use(
      http.get(`${base}/api/v1/admin/orders/${orderId}/charges`, () => HttpResponse.json({ items: [] })),
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges`, async ({ request }) => {
        keys.create = request.headers.get('Idempotency-Key')
        expect(await request.json()).toEqual({ kind: 'deposit' })
        return HttpResponse.json({ id: chargeId }, { status: 201 })
      }),
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges/${chargeId}/cancel`, () => HttpResponse.json({ id: chargeId })),
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges/${chargeId}/refund`, async ({ request }) => {
        keys.refund = request.headers.get('Idempotency-Key')
        expect(await request.json()).toEqual({ attemptId: 'a1', amountCents: 1000 })
        return HttpResponse.json({ id: chargeId })
      }),
    )

    await expect(listOrderCharges(client, orderId)).resolves.toEqual({ items: [] })
    await createOrderCharge(client, orderId, { kind: 'deposit' }, 'key-1')
    await cancelOrderCharge(client, orderId, chargeId)
    await refundOrderCharge(client, orderId, chargeId, { attemptId: 'a1', amountCents: 1000 }, 'key-2')

    expect(keys).toEqual({ create: 'key-1', refund: 'key-2' })
  })

  it('sends the Cobrança link: a POST with no amount, answering the new tracking link', async () => {
    const link = { trackingUrl: 'https://loja.encomendo.com.br/p/novo', whatsappUrl: 'https://wa.me/5592991234567?text=x' }
    let body: unknown = 'unread'
    server.use(
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges/${chargeId}/tracking-link`, async ({ request }) => {
        body = await request.json()
        return HttpResponse.json(link)
      }),
    )

    await expect(sendChargeLink(client, orderId, chargeId)).resolves.toEqual(link)
    expect(body).toEqual({})
  })

  it('throws charge_not_open when the Cobrança can no longer be paid', async () => {
    server.use(
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges/${chargeId}/tracking-link`, () =>
        HttpResponse.json({ status: 409, code: 'charge_not_open', title: 'Aberta' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } }),
      ),
    )

    await expect(sendChargeLink(client, orderId, chargeId)).rejects.toMatchObject({ code: 'charge_not_open', status: 409 })
  })

  it('throws the problem code of a refusal', async () => {
    server.use(
      http.post(`${base}/api/v1/admin/orders/${orderId}/charges`, () =>
        HttpResponse.json({ status: 400, code: 'below_minimum', title: 'Pagamentos online a partir de R$ 5,00.' }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
      ),
    )

    await expect(createOrderCharge(client, orderId, { kind: 'balance' }, 'key-3')).rejects.toMatchObject({ code: 'below_minimum' })
    await expect(createOrderCharge(client, orderId, { kind: 'balance' }, 'key-3')).rejects.toBeInstanceOf(ApiError)
  })
})
