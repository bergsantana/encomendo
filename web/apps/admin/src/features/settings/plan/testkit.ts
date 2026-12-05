import type { Billing, BillingInstallmentLine, BillingInvoice, PlanChangePreview, PlanOffer, StorePlan } from '@encomendo/api'
import { http, HttpResponse } from 'msw'
import type { SetupServer } from 'msw/node'

// Fixtures and handlers the Plano specs share: what the billing routes of
// docs/api/openapi.yaml answer, written out as the API would send them. The
// prices and rates are the plan table of ADR 0049 section 1; nothing in a spec
// works an amount out, it only reads what the handler sent.

/** offers is the catalogue: three plans, each monthly and yearly, at version 1. */
export const offers: PlanOffer[] = [
  { plan: 'basico', cycle: 'monthly', version: 1, priceCents: 5000, feeBasisPoints: 100, rank: 1, features: [] },
  { plan: 'basico', cycle: 'yearly', version: 1, priceCents: 50000, feeBasisPoints: 85, rank: 1, features: [], yearlySavingCents: 10000 },
  { plan: 'profissional', cycle: 'monthly', version: 1, priceCents: 11000, feeBasisPoints: 70, rank: 2, features: ['ads', 'leads', 'campaigns'] },
  { plan: 'profissional', cycle: 'yearly', version: 1, priceCents: 80000, feeBasisPoints: 60, rank: 2, features: ['ads', 'leads', 'campaigns'], yearlySavingCents: 52000 },
  { plan: 'avancado', cycle: 'monthly', version: 1, priceCents: 22000, feeBasisPoints: 25, rank: 3, features: ['ads', 'leads', 'campaigns'] },
  { plan: 'avancado', cycle: 'yearly', version: 1, priceCents: 180000, feeBasisPoints: 21, rank: 3, features: ['ads', 'leads', 'campaigns'], yearlySavingCents: 84000 },
]

const allFeatures: StorePlan['features'] = ['ads', 'leads', 'campaigns']

/** planOf is `GET /admin/plan` for a store paid up on Profissional mensal, unless a spec changes it. */
export function planOf(overrides: Partial<StorePlan> = {}): StorePlan {
  return { plan: 'profissional', cycle: 'monthly', version: 1, state: 'active', periodEnd: '2026-12-25', features: allFeatures, unpaid: false, ...overrides }
}

/** billingOf is `GET /admin/billing`: the plan above with the catalogue, the Dados de cobrança saved and no open invoice. */
export function billingOf(overrides: Partial<Billing> = {}): Billing {
  return {
    ...planOf(),
    version: 3,
    details: { name: 'Alta RPM Ltda', email: 'financeiro@altarpm.com.br', document: '**.222.333/0001-**' },
    termsVersion: 2,
    termsAccepted: 2,
    plans: offers,
    openInvoices: [],
    cancelOutcome: { effectiveOn: '2026-12-25', atOnce: false },
    ...overrides,
  }
}

/** trialBilling is a store on day 4 of its free trial of Profissional (10 days left), with nothing chosen and no details yet. */
export function trialBilling(overrides: Partial<Billing> = {}): Billing {
  return billingOf({
    state: 'trialing',
    trialEndsAt: '2026-12-19',
    trialDaysLeft: 10,
    firstInvoiceOn: '2026-12-19',
    periodEnd: undefined,
    details: undefined,
    termsAccepted: 0,
    cancelOutcome: { effectiveOn: '2026-12-19', atOnce: false },
    ...overrides,
  })
}

/** invoiceOf is one Fatura: an open renewal of Profissional mensal unless a spec changes it. */
export function invoiceOf(overrides: Partial<BillingInvoice> = {}): BillingInvoice {
  return {
    id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9001',
    kind: 'renewal',
    plan: { plan: 'profissional', cycle: 'monthly', version: 1 },
    periodStart: '2026-12-26',
    periodEnd: '2027-01-25',
    amountCents: 11000,
    dueOn: '2026-12-25',
    state: 'open',
    allowsInstallments: false,
    overdue: false,
    ...overrides,
  }
}

/** yearlyInvoice is an open invoice of Profissional anual, the one that may be paid in 12x. */
export function yearlyInvoice(overrides: Partial<BillingInvoice> = {}): BillingInvoice {
  return invoiceOf({ id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c9002', plan: { plan: 'profissional', cycle: 'yearly', version: 1 }, amountCents: 80000, periodEnd: '2027-12-25', allowsInstallments: true, ...overrides })
}

/** twelveLines are the "Em quantas vezes?" lines for R$ 800,00: 1x without a surcharge, and the example of the design document at 12x. */
export const installmentLines: BillingInstallmentLine[] = [
  { installments: 1, installmentCents: 80000, totalCents: 80000, surchargeCents: 0 },
  { installments: 2, installmentCents: 40250, totalCents: 80500, surchargeCents: 500 },
  { installments: 12, installmentCents: 6736, totalCents: 80834, surchargeCents: 834 },
]

/** upgradeNow is the preview of an upgrade at once, with R$ 30,00 due today for the 20 days to 25/12/2026. */
export const upgradeNow: PlanChangePreview = {
  plan: 'avancado',
  cycle: 'monthly',
  version: 1,
  effective: 'now',
  effectiveOn: '2026-12-05',
  chargeCents: 3000,
  waived: false,
  feeBasisPoints: 25,
  removesFeatures: [],
  reissues: false,
  daysLeft: 20,
  until: '2026-12-25',
}

/** planFromBilling is what `GET /admin/plan` answers for a subscription: the same fields, without the Dono's view. */
export function planFromBilling(billing: Billing): StorePlan {
  const copy: StorePlan = { plan: billing.plan, cycle: billing.cycle, version: 1, state: billing.state, features: billing.features, unpaid: billing.unpaid }
  for (const key of ['trialEndsAt', 'periodEnd', 'graceEndsAt', 'cancelOn', 'firstInvoiceOn', 'suspendedOn', 'overdueOn'] as const) {
    const day = billing[key]
    if (day !== undefined) copy[key] = day
  }
  if (billing.trialDaysLeft !== undefined) copy.trialDaysLeft = billing.trialDaysLeft
  if (billing.cancelDaysLeft !== undefined) copy.cancelDaysLeft = billing.cancelDaysLeft
  if (billing.pendingChange !== undefined) copy.pendingChange = billing.pendingChange
  return copy
}

/** previewOf is the preview of a change: an upgrade at once with nothing to pay, unless a spec says otherwise. */
export function previewOf(overrides: Partial<PlanChangePreview> = {}): PlanChangePreview {
  return { ...upgradeNow, chargeCents: 0, waived: false, ...overrides }
}

/** Call is one request a spec's handlers saw. */
export interface Call {
  method: string
  path: string
  search: string
  key: string | null
  body: unknown
}

/** Answers are what the handlers send; a spec changes one to make a call refuse or answer otherwise. A Response is sent as it is. */
export interface Answers {
  plan: StorePlan | Response
  billing: Billing | Response
  invoices: BillingInvoice[]
  /** olderInvoices is the page after `nextCursor`; when set, the first page names it. */
  olderInvoices?: BillingInvoice[]
  preview: PlanChangePreview | Response
  change: Billing | Response
  details: Billing | Response
  keepPlan: Billing | Response
  cancel: Billing | Response
  keep: Billing | Response
  lines: BillingInstallmentLine[] | Response
  pay: { invoiceUrl: string; totalCents: number; surchargeCents: number } | Response
}

/** Served is the log of what the handlers saw, and the answers a spec may change while it runs. */
export interface Served {
  calls: Call[]
  answers: Answers
  /** to returns the calls whose method and path (after /api/v1/admin) match. */
  to(method: string, path: string): Call[]
}

const answer = <T extends object>(value: T | Response) => (value instanceof Response ? value.clone() : HttpResponse.json(value))

/**
 * serveBilling puts the billing handlers on a server: every call is logged with
 * its Idempotency-Key and body, and answers come from `answers`, which a spec may
 * change while it runs. By default the store is paid up and every change works.
 */
export function serveBilling(server: SetupServer, overrides: Partial<Answers> = {}): Served {
  const calls: Call[] = []
  const answers: Answers = {
    plan: overrides.billing === undefined || overrides.billing instanceof Response ? planOf() : planFromBilling(overrides.billing),
    billing: billingOf(),
    invoices: [],
    preview: upgradeNow,
    change: billingOf(),
    details: billingOf(),
    keepPlan: billingOf(),
    cancel: billingOf(),
    keep: billingOf(),
    lines: installmentLines,
    pay: { invoiceUrl: 'https://sandbox.asaas.com/i/abc123', totalCents: 11000, surchargeCents: 0 },
    ...overrides,
  }
  async function log(request: Request): Promise<void> {
    const url = new URL(request.url)
    const text = request.method === 'GET' || request.method === 'DELETE' ? '' : await request.clone().text()
    calls.push({ method: request.method, path: url.pathname.replace('/api/v1/admin', ''), search: url.search, key: request.headers.get('Idempotency-Key'), body: text === '' ? null : JSON.parse(text) })
  }
  const on = (method: 'get' | 'post' | 'put' | 'delete', path: string, reply: () => Response) =>
    http[method](`*/api/v1/admin${path}`, async ({ request }) => {
      await log(request)
      return reply()
    })
  server.use(
    on('get', '/plan', () => answer(answers.plan)),
    on('get', '/billing', () => answer(answers.billing)),
    http.get('*/api/v1/admin/billing/invoices', async ({ request }) => {
      await log(request)
      const older = answers.olderInvoices
      if (new URL(request.url).searchParams.has('cursor')) return HttpResponse.json({ items: older ?? [] })
      return HttpResponse.json(older === undefined ? { items: answers.invoices } : { items: answers.invoices, nextCursor: 'c2' })
    }),
    on('get', '/billing/invoices/:invoiceId/installments', () => (Array.isArray(answers.lines) ? HttpResponse.json({ items: answers.lines }) : answer(answers.lines))),
    on('post', '/billing/plan-change/preview', () => answer(answers.preview)),
    on('put', '/billing/plan', () => answer(answers.change)),
    on('put', '/billing/details', () => answer(answers.details)),
    on('delete', '/billing/plan-change', () => answer(answers.keepPlan)),
    on('post', '/billing/cancel', () => answer(answers.cancel)),
    on('delete', '/billing/cancel', () => answer(answers.keep)),
    on('post', '/billing/invoices/:invoiceId/pay', () => answer(answers.pay)),
  )
  return { calls, answers, to: (method, path) => calls.filter((call) => call.method === method && call.path === path) }
}
