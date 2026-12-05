import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import {
  cancelPlanChange,
  cancelSubscription,
  changePlan,
  getBilling,
  getStorePlan,
  keepSubscription,
  listBillingInvoices,
  listInvoiceInstallments,
  payInvoice,
  previewPlanChange,
  setBillingDetails,
} from './billing'
import { ApiError, createHttpClient } from './http'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const plan = { plan: 'profissional', cycle: 'monthly', version: 1, state: 'trialing', trialEndsAt: '2026-12-19', features: ['ads', 'leads', 'campaigns'] }
const billing = { ...plan, version: 3, termsVersion: 2, termsAccepted: 0, plans: [], openInvoices: [] }
const choice = { plan: 'avancado', cycle: 'yearly', version: 1 } as const
const invoiceId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d01'

const refusal = (status: number, code: string) => HttpResponse.json({ status, code, title: 'Recusado' }, { status, headers: { 'Content-Type': 'application/problem+json' } })

describe('billing', () => {
  it('reads the plan, and a 404 is an ApiError the store features read as "billing is off"', async () => {
    server.use(http.get(`${base}/api/v1/admin/plan`, () => HttpResponse.json(plan)))
    await expect(getStorePlan(client)).resolves.toEqual(plan)

    server.use(http.get(`${base}/api/v1/admin/plan`, () => refusal(404, 'not_found')))
    await expect(getStorePlan(client)).rejects.toMatchObject({ status: 404 })
  })

  it('reads Plano for the Dono', async () => {
    server.use(http.get(`${base}/api/v1/admin/billing`, () => HttpResponse.json(billing)))
    await expect(getBilling(client)).resolves.toEqual(billing)
  })

  it('saves the Dados de cobrança with its Idempotency-Key and sends the document as kind and characters', async () => {
    let seen: { key: string | null; body: unknown } | null = null
    server.use(
      http.put(`${base}/api/v1/admin/billing/details`, async ({ request }) => {
        seen = { key: request.headers.get('Idempotency-Key'), body: await request.json() }
        return HttpResponse.json(billing)
      }),
    )
    const body = { name: 'Alta RPM', document: { kind: 'cnpj', value: '11222333000181' }, email: 'financeiro@altarpm.com.br', acceptedTerms: true } as const

    await setBillingDetails(client, body, 'key-1')

    expect(seen).toEqual({ key: 'key-1', body })
  })

  it('surfaces what Asaas refused on the details', async () => {
    server.use(http.put(`${base}/api/v1/admin/billing/details`, () => refusal(422, 'provider_refused')))
    const failure = await setBillingDetails(client, { name: 'A', document: { kind: 'cpf', value: '1' }, email: 'a@a.com', acceptedTerms: true }, 'key-1').catch((error: unknown) => error)
    expect(failure).toBeInstanceOf(ApiError)
    expect(failure).toMatchObject({ status: 422, code: 'provider_refused' })
  })

  it('previews a change with a POST and no key, since it changes nothing', async () => {
    let seen: { key: string | null; body: unknown } | null = null
    const preview = { ...choice, effective: 'now', chargeCents: 3000, waived: false, feeBasisPoints: 21, removesFeatures: [] }
    server.use(
      http.post(`${base}/api/v1/admin/billing/plan-change/preview`, async ({ request }) => {
        seen = { key: request.headers.get('Idempotency-Key'), body: await request.json() }
        return HttpResponse.json(preview)
      }),
    )

    await expect(previewPlanChange(client, choice)).resolves.toEqual(preview)
    expect(seen).toEqual({ key: null, body: choice })
  })

  it('changes the plan with its key', async () => {
    let key: string | null = null
    server.use(
      http.put(`${base}/api/v1/admin/billing/plan`, ({ request }) => {
        key = request.headers.get('Idempotency-Key')
        return HttpResponse.json(billing)
      }),
    )

    await changePlan(client, choice, 'key-2')

    expect(key).toBe('key-2')
  })

  it('withdraws a change, and a cancel, with the version as a query parameter since a DELETE has no body', async () => {
    const seen: string[] = []
    server.use(
      http.delete(`${base}/api/v1/admin/billing/plan-change`, ({ request }) => {
        seen.push(`plan-change ${new URL(request.url).search}`)
        return HttpResponse.json(billing)
      }),
      http.delete(`${base}/api/v1/admin/billing/cancel`, ({ request }) => {
        seen.push(`cancel ${new URL(request.url).search}`)
        return HttpResponse.json(billing)
      }),
    )

    await cancelPlanChange(client, 3)
    await keepSubscription(client, 4)

    expect(seen).toEqual(['plan-change ?version=3', 'cancel ?version=4'])
  })

  it('cancels the subscription with the version in the body', async () => {
    let body: unknown
    server.use(
      http.post(`${base}/api/v1/admin/billing/cancel`, async ({ request }) => {
        body = await request.json()
        return HttpResponse.json(billing)
      }),
    )

    await cancelSubscription(client, 3)

    expect(body).toEqual({ version: 3 })
  })

  it('lists the invoices by cursor', async () => {
    const seen: string[] = []
    server.use(
      http.get(`${base}/api/v1/admin/billing/invoices`, ({ request }) => {
        seen.push(new URL(request.url).search)
        return HttpResponse.json({ items: [], nextCursor: 'c2' })
      }),
    )

    await expect(listBillingInvoices(client, { cursor: 'c1', limit: 20 })).resolves.toEqual({ items: [], nextCursor: 'c2' })
    await listBillingInvoices(client)

    expect(seen).toEqual(['?cursor=c1&limit=20', ''])
  })

  it('reads the installment lines as a list', async () => {
    const lines = [{ installments: 1, installmentCents: 80000, totalCents: 80000, surchargeCents: 0 }]
    server.use(http.get(`${base}/api/v1/admin/billing/invoices/${invoiceId}/installments`, () => HttpResponse.json({ items: lines })))

    await expect(listInvoiceInstallments(client, invoiceId)).resolves.toEqual(lines)
  })

  it('pays with the mode and the key, and never an amount', async () => {
    let seen: { key: string | null; body: unknown } | null = null
    server.use(
      http.post(`${base}/api/v1/admin/billing/invoices/${invoiceId}/pay`, async ({ request }) => {
        seen = { key: request.headers.get('Idempotency-Key'), body: await request.json() }
        return HttpResponse.json({ invoiceUrl: 'https://sandbox.asaas.com/i/abc', totalCents: 80834, surchargeCents: 834 })
      }),
    )

    const answer = await payInvoice(client, invoiceId, { mode: 'card_installments', installments: 12 }, 'key-3')

    expect(answer.invoiceUrl).toBe('https://sandbox.asaas.com/i/abc')
    expect(seen).toEqual({ key: 'key-3', body: { mode: 'card_installments', installments: 12 } })
  })
})
