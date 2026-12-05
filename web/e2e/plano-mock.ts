import type { Page, Route } from '@playwright/test'

// The API of Configurações › Plano for the specs that run against `vite
// preview`, with no backend (plano.mock.spec.ts and phone-plano.mock.spec.ts).
// The answers are written from docs/api/openapi.yaml, tag `billing`: the
// subscription is kept in memory, so a choice, a cancel or a payment shows on
// the next read, and every call is recorded for the spec to look at. The real
// server, with its fake Asaas, is covered by the backend's billing e2e.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

/** day is the civil day `offset` days from now, as "2026-12-08". */
const day = (offset: number): string => {
  const moment = new Date()
  moment.setUTCDate(moment.getUTCDate() + offset)
  return moment.toISOString().slice(0, 10)
}

const catalogue = [
  { plan: 'basico', cycle: 'monthly', version: 1, priceCents: 5000, feeBasisPoints: 100, rank: 1, features: [] },
  { plan: 'basico', cycle: 'yearly', version: 1, priceCents: 50000, feeBasisPoints: 85, rank: 1, features: [], yearlySavingCents: 10000 },
  { plan: 'profissional', cycle: 'monthly', version: 1, priceCents: 11000, feeBasisPoints: 70, rank: 2, features: ['ads', 'leads', 'campaigns'] },
  { plan: 'profissional', cycle: 'yearly', version: 1, priceCents: 80000, feeBasisPoints: 60, rank: 2, features: ['ads', 'leads', 'campaigns'], yearlySavingCents: 52000 },
  { plan: 'avancado', cycle: 'monthly', version: 1, priceCents: 22000, feeBasisPoints: 25, rank: 3, features: ['ads', 'leads', 'campaigns'] },
  { plan: 'avancado', cycle: 'yearly', version: 1, priceCents: 180000, feeBasisPoints: 21, rank: 3, features: ['ads', 'leads', 'campaigns'], yearlySavingCents: 84000 },
]
const everything = ['ads', 'leads', 'campaigns']

/** Scenario is the state the subscription starts in. */
export type Scenario = 'trial' | 'active' | 'yearly' | 'basic' | 'past_due' | 'suspended'

/** Call is one request the screen made, for a spec to look at. */
export interface Call {
  method: string
  path: string
  key: string | null
  body: unknown
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  calls: Call[]
  /** billing is the subscription as the next read answers it. */
  billing: Record<string, unknown>
  /** invoices are the Faturas, newest first. */
  invoices: Record<string, unknown>[]
  /** to returns the calls with that method and path. */
  to(method: string, path: string): Call[]
}

const invoice = (n: number, overrides: Record<string, unknown> = {}) => ({
  id: id(0x9000 + n),
  kind: 'renewal',
  plan: { plan: 'profissional', cycle: 'monthly', version: 1 },
  periodStart: day(1),
  periodEnd: day(31),
  amountCents: 11000,
  dueOn: day(0),
  state: 'open',
  allowsInstallments: false,
  overdue: false,
  ...overrides,
})

function start(scenario: Scenario): { billing: Record<string, unknown>; invoices: Record<string, unknown>[] } {
  const common = { plan: 'profissional', cycle: 'monthly', version: 1, features: everything, plans: catalogue, termsVersion: 2, unpaid: false }
  const details = { name: 'Alta RPM Ltda', email: 'financeiro@altarpm.com.br', document: '**.222.333/0001-**' }
  const paid = { ...common, state: 'active', periodEnd: day(20), details, termsAccepted: 2, openInvoices: [], cancelOutcome: { effectiveOn: day(20), atOnce: false } }
  const base = { ...paid, version: 3 }
  switch (scenario) {
    case 'trial':
      return {
        billing: { ...base, state: 'trialing', trialEndsAt: day(10), trialDaysLeft: 10, firstInvoiceOn: day(10), periodEnd: undefined, details: undefined, termsAccepted: 0, cancelOutcome: { effectiveOn: day(10), atOnce: false } },
        invoices: [],
      }
    case 'basic':
      return { billing: { ...base, plan: 'basico', features: [] }, invoices: [] }
    case 'yearly': {
      const open = invoice(1, { plan: { plan: 'profissional', cycle: 'yearly', version: 1 }, amountCents: 80000, allowsInstallments: true, dueOn: day(5) })
      return { billing: { ...base, cycle: 'yearly', openInvoices: [open] }, invoices: [open] }
    }
    case 'past_due': {
      const open = invoice(2, { dueOn: day(-3), overdue: true })
      return { billing: { ...base, state: 'past_due', graceEndsAt: day(4), overdueOn: day(-3), openInvoices: [open], cancelOutcome: { effectiveOn: day(0), atOnce: true } }, invoices: [open] }
    }
    case 'suspended': {
      const open = invoice(3, { dueOn: day(-10), overdue: true })
      return { billing: { ...base, state: 'suspended', unpaid: true, graceEndsAt: day(-3), suspendedOn: day(-3), overdueOn: day(-10), openInvoices: [open], cancelOutcome: undefined }, invoices: [open] }
    }
    default:
      return { billing: base, invoices: [] }
  }
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

/** mockPlano answers the API for the signed-in member: the session, the shell and the billing routes, in the scenario's state. */
export async function mockPlano(page: Page, scenario: Scenario, role: 'owner' | 'staff' = 'owner'): Promise<Mock> {
  const initial = start(scenario)
  const calls: Call[] = []
  const mock: Mock = { calls, billing: initial.billing, invoices: initial.invoices, to: (method, path) => calls.filter((call) => call.method === method && call.path === path) }
  const unpaid = scenario === 'suspended'
  const tenant = unpaid ? { ...store, unpaid: true } : store
  const permissions = role === 'owner' ? ['order:read', 'settings:read', 'settings:write', 'billing:manage', 'ads:read', 'ads:connect', 'ads:manage'] : ['order:read', 'settings:read', 'ads:read']
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant, role, permissions, memberships: [{ tenant, role, status: 'active' }] }

  // The window Asaas's page opens in is not a page of this app: answer it with a stub.
  await page.context().route('https://sandbox.asaas.com/**', (route) => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Asaas</title><h1>Pagamento no Asaas</h1>' }))
  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const text = request.postData()
    calls.push({ method, path, key: request.headers()['idempotency-key'] ?? null, body: text === null ? null : (JSON.parse(text) as unknown) })
    const billing = mock.billing as Record<string, any> // eslint-disable-line @typescript-eslint/no-explicit-any -- the mock edits an untyped JSON document
    const features = (billing.features as string[]) ?? []

    const planOnly = path === '/plan' || path.startsWith('/billing') || path === '/me' || path === '/store-words'
    if (unpaid && !planOnly) return problem(route, 403, 'tenant_unpaid', 'Esta loja está suspensa por falta de pagamento do Encomendo.')
    if (path === '/plan') {
      if (unpaid && role !== 'owner') return problem(route, 403, 'tenant_unpaid', 'Esta loja está suspensa por falta de pagamento do Encomendo.')
      // The plan read carries the subscription's own fields, none of the Dono's view.
      const own = ['trialEndsAt', 'periodEnd', 'graceEndsAt', 'pendingChange', 'cancelOn', 'trialDaysLeft', 'cancelDaysLeft', 'firstInvoiceOn', 'suspendedOn', 'overdueOn'] as const
      const view = { plan: billing.plan, cycle: billing.cycle, version: 1, state: billing.state, features, unpaid: billing.unpaid, ...Object.fromEntries(own.map((key) => [key, billing[key]])) }
      return route.fulfill({ json: view })
    }
    if (path.startsWith('/billing') && role !== 'owner') return problem(route, 403, 'forbidden', 'Sem permissão.')

    switch (`${method} ${path}`) {
      case 'GET /settings':
        return route.fulfill({ json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'UTC', currency: 'BRL', statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] }, version: 1 } })
      case 'GET /store-words':
        return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
      case 'GET /status-workflows':
        return route.fulfill({ json: { items: [] } })
      case 'GET /production/stages':
        return route.fulfill({ json: { stages: [], version: 0 } })
      case 'GET /shipping/settings':
        return route.fulfill({ json: { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } } })
      case 'GET /today':
        return route.fulfill({ json: { today: day(0), counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false } })
      case 'GET /leads/today':
        return route.fulfill({ json: { newCount: 0 } })
      case 'GET /ads/meta/connection':
        return features.includes('ads') ? route.fulfill({ json: { state: 'none' } }) : problem(route, 403, 'plan_feature_unavailable', 'Disponível nos planos Profissional e Avançado.')
      case 'GET /ads/settings':
        return route.fulfill({ json: { formPrivacyUrl: '', privacyPageNeedsWhatsapp: false, version: 0 } })
      case 'GET /billing':
        return route.fulfill({ json: billing })
      case 'GET /billing/invoices':
        return route.fulfill({ json: { items: mock.invoices } })
      case 'PUT /billing/details': {
        const body = JSON.parse(text ?? '{}') as { name: string; email: string }
        billing.details = { name: body.name, email: body.email, document: '***.982.247-**' }
        billing.termsAccepted = 2
        return route.fulfill({ json: billing })
      }
      case 'POST /billing/plan-change/preview': {
        const choice = JSON.parse(text ?? '{}') as { plan: string; cycle: string; version: number }
        const removes = choice.plan === 'basico' ? everything : []
        if (billing.state === 'trialing') return route.fulfill({ json: { ...choice, effective: 'trial_end', effectiveOn: billing.trialEndsAt, chargeCents: 0, waived: false, feeBasisPoints: 25, removesFeatures: removes, reissues: false } })
        if (billing.state === 'suspended' || billing.state === 'past_due') {
          const price = catalogue.find((offer) => offer.plan === choice.plan && offer.cycle === choice.cycle)?.priceCents ?? 0
          return route.fulfill({ json: { ...choice, effective: 'now', effectiveOn: day(0), chargeCents: price, waived: false, feeBasisPoints: 100, removesFeatures: removes, reissues: true } })
        }
        if (choice.plan === 'basico') return route.fulfill({ json: { ...choice, effective: 'period_end', effectiveOn: billing.periodEnd, chargeCents: 0, waived: false, feeBasisPoints: 100, removesFeatures: everything, reissues: false } })
        return route.fulfill({ json: { ...choice, effective: 'now', effectiveOn: day(0), chargeCents: 3000, waived: false, feeBasisPoints: 25, removesFeatures: [], reissues: false, daysLeft: 20, until: billing.periodEnd } })
      }
      case 'PUT /billing/plan': {
        const choice = JSON.parse(text ?? '{}') as { plan: string; cycle: string; version: number }
        if (billing.state === 'trialing') billing.pendingChange = { ...choice, effectiveOn: billing.trialEndsAt }
        else if (billing.state === 'suspended') {
          billing.plan = choice.plan
          billing.cycle = choice.cycle
          billing.features = choice.plan === 'basico' ? [] : everything
        } else if (choice.plan === 'basico') billing.pendingChange = { ...choice, effectiveOn: billing.periodEnd }
        else {
          billing.plan = choice.plan
          billing.features = everything
        }
        return route.fulfill({ json: billing })
      }
      case 'DELETE /billing/plan-change':
        delete billing.pendingChange
        return route.fulfill({ json: billing })
      case 'POST /billing/cancel':
        billing.cancelOn = billing.state === 'trialing' ? billing.trialEndsAt : billing.periodEnd
        return route.fulfill({ json: billing })
      case 'DELETE /billing/cancel':
        delete billing.cancelOn
        return route.fulfill({ json: billing })
      default:
    }
    if (method === 'GET' && /^\/billing\/invoices\/[^/]+\/installments$/.test(path)) {
      return route.fulfill({
        json: {
          items: [
            { installments: 1, installmentCents: 80000, totalCents: 80000, surchargeCents: 0 },
            { installments: 2, installmentCents: 40250, totalCents: 80500, surchargeCents: 500 },
            { installments: 12, installmentCents: 6736, totalCents: 80834, surchargeCents: 834 },
          ],
        },
      })
    }
    if (method === 'POST' && /^\/billing\/invoices\/[^/]+\/pay$/.test(path)) return route.fulfill({ json: { invoiceUrl: 'https://sandbox.asaas.com/i/e2e', totalCents: 11000, surchargeCents: 0 } })
    // Anything else of the shell (Meta's other routes, the campaigns, payments) is off in this mock.
    return problem(route, 404, 'not_found', 'Não encontrado')
  })

  return mock
}
