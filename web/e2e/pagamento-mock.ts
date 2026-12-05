import type { Page, Route } from '@playwright/test'

// The API of Configurações › Pagamento for the specs that run against `vite
// preview`, with no backend (pagamento.mock.spec.ts and
// phone-pagamento.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `payments`: the account is kept in memory, so an
// unlink shows on the next read, and every call is recorded for the spec to look
// at. "Antecipação automática do cartão" (switch, cost note and "Taxa de
// antecipação", ADR 0048) answers like the server; "Desvincular conta do Asaas"
// (ADR 0047) answers 204 or, when the spec asks for it, the 409 `account_in_use`
// with what is open. The real server is covered by the payments flow (m10-*.ts).

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const brl = (cents: number) => ({ cents, currency: 'BRL' })

/** orderIds are the orders a refusal names, by number. */
export const orderIds = { 'P-0231': id(0x231), 'P-0230': id(0x230) }

/** OpenItem is one kind of open thing of a refusal. */
export interface OpenItem {
  kind: string
  count: number
}

/** Estimate is the cost note of the anticipation (`anticipationEstimate`), as a spec may change it. */
export interface Estimate {
  source: 'asaas' | 'table'
  suspect: boolean
  suspectBasisPoints?: number
}

/** Mock is what a spec can look at, and change, after the screen called the API. */
export interface Mock {
  /** anticipation is "Antecipação automática do cartão"; a PUT changes it. */
  anticipation: boolean
  /** payer is "Taxa de antecipação"; a PUT changes it. */
  payer: 'store' | 'client'
  /** payerCalls are the Idempotency-Key and body of every PUT of "Taxa de antecipação". */
  payerCalls: { key: string | null; body: Record<string, unknown> }[]
  /** estimate is the cost note the account carries. */
  estimate: Estimate
  /** feeBasisPoints is the store's Taxa do Encomendo. */
  feeBasisPoints: number
  /** unlinks counts the DELETE calls. */
  unlinks: number
  /** refusal, when set, is what the next unlink answers as `account_in_use`; the account stays. */
  refusal: { openItems: OpenItem[]; references: { id: string; name: string }[] } | null
  /** exists is whether the store has an account; an unlink clears it. */
  exists: boolean
}

/** estimateView is the cost note: the rates and the two examples of R$ 1.000,00, as the server prices them from its table (2,00% and 2,49% ao mês). */
const estimateView = (estimate: Estimate) => ({
  cardOneMonthlyBasisPoints: estimate.source === 'table' ? 200 : 189,
  cardInstallmentMonthlyBasisPoints: estimate.source === 'table' ? 249 : 199,
  source: estimate.source,
  suspect: estimate.suspect,
  ...(estimate.suspectBasisPoints === undefined ? {} : { suspectBasisPoints: estimate.suspectBasisPoints }),
  examples: [
    { installments: 1, amount: brl(100000), cost: brl(estimate.source === 'table' ? 2000 : 1890) },
    { installments: 3, amount: brl(100000), cost: brl(estimate.source === 'table' ? 4980 : 3980) },
  ],
})

const accountView = (mock: Mock, state: string) => ({
  exists: mock.exists,
  ...(mock.exists ? { id: id(0x7001), state } : {}),
  approved: mock.exists && state === 'approved',
  anticipation: mock.anticipation,
  anticipationAvailable: mock.exists && state === 'approved',
  anticipationCost: null,
  anticipationEstimate: mock.exists && state === 'approved' ? estimateView(mock.estimate) : null,
  feeBasisPoints: mock.feeBasisPoints,
  ...(mock.exists && state === 'approved' ? { installmentCost: 'store', anticipationPayer: mock.payer } : {}),
  ownRates: false,
  termsAccepted: mock.exists ? 1 : 0,
  termsCurrent: 1,
  termsLabel: '2026-12-02',
  needsTerms: false,
  minimum: brl(500),
})

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

/** mockPagamento answers the API for the signed-in Dono: the session, Configurações and the payment account in `state`. */
export async function mockPagamento(page: Page, state = 'approved'): Promise<Mock> {
  const mock: Mock = { unlinks: 0, refusal: null, exists: true, anticipation: false, payer: 'store', payerCalls: [], estimate: { source: 'table', suspect: false }, feeBasisPoints: 100 }
  const session = {
    accessToken: 'e2e-access',
    tokenType: 'Bearer',
    expiresIn: 900,
    user: ana,
    tenant: store,
    role: 'owner',
    permissions: ['order:read', 'settings:read', 'settings:write', 'payment:account', 'catalog:read'],
    memberships: [{ tenant: store, role: 'owner', status: 'active' }],
  }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()

    if (path === '/settings') {
      return route.fulfill({
        json: {
          stockEnabled: false,
          productionEnabled: false,
          purchaseBeforeDeposit: false,
          depositPercent: 50,
          assemblyDays: 3,
          safetyMarginDays: 2,
          whatsappPhone: null,
          timeZone: 'America/Sao_Paulo',
          currency: 'BRL',
          statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
          version: 1,
        },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/status-workflows') return route.fulfill({ json: { items: [] } })
    if (path === '/production/stages') return route.fulfill({ json: { stages: [], version: 0 } })
    if (path === '/shipping/settings') {
      return route.fulfill({ json: { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: brl(0) }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } } })
    }
    if (path === '/shipping/connection') return route.fulfill({ json: { state: 'none' } })
    if (path === '/payments/account' && method === 'GET') return route.fulfill({ json: accountView(mock, state) })
    if (path === '/payments/account/anticipation' && method === 'PUT') {
      mock.anticipation = (JSON.parse(request.postData() ?? '{}') as { enabled: boolean }).enabled
      return route.fulfill({ json: accountView(mock, state) })
    }
    if (path === '/payments/account/anticipation-payer' && method === 'PUT') {
      const body = JSON.parse(request.postData() ?? '{}') as { payer: 'store' | 'client' }
      mock.payerCalls.push({ key: request.headers()['idempotency-key'] ?? null, body })
      mock.payer = body.payer
      return route.fulfill({ json: accountView(mock, state) })
    }
    if (path === '/payments/fees') return route.fulfill({ json: { items: [] } })
    if (path === '/payments/account' && method === 'DELETE') {
      mock.unlinks += 1
      if (!mock.exists) return problem(route, 404, 'payment_account_not_found', 'A loja não tem conta no Asaas.')
      if (mock.refusal !== null) {
        return problem(route, 409, 'account_in_use', 'Não dá para desvincular agora. Resolva antes as cobranças e os pagamentos em aberto.', mock.refusal)
      }
      mock.exists = false
      return route.fulfill({ status: 204 })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })

  return mock
}
