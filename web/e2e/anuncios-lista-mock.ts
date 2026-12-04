import type { Page, Route } from '@playwright/test'

// The API of Anúncios (ADR 0043, phase 2) for the specs that run against `vite
// preview`, with no backend (anuncios-lista.mock.spec.ts and
// phone-anuncios-lista.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `ads`. The ads are kept in memory, so a created ad
// shows in the list and a pause shows on its page; every write is recorded for
// the spec to look at. Money, the minimum, the plan and the results are written
// out here as the server would send them.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const itemId = id(101)
const photoId = id(301)

type Row = Record<string, unknown> & { id: string; status: string; version: number }

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  /** ads are the store's ads, newest first. */
  ads: Row[]
  /** creates holds the body and the Idempotency-Key of every "Criar anúncio". */
  creates: { key: string | null; body: Record<string, unknown> }[]
  /** actions lists "pause", "end", … in the order the screen called them. */
  actions: string[]
  /** budgetLimit makes the next "Mudar orçamento" answer `budget_change_limit`. */
  budgetLimit: boolean
}

/** Options changes what the mock starts with. */
export interface Options {
  /** role signs in as the Dono (the default), the Admin or the Funcionário, who read Anúncios without buttons. */
  role?: 'owner' | 'admin' | 'staff'
}

const permissions = {
  owner: ['order:read', 'settings:read', 'settings:write', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage', 'ads:connect'],
  admin: ['order:read', 'settings:read', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage'],
  staff: ['order:read', 'catalog:read', 'ads:read'],
}

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

function summary(row: Row): Record<string, unknown> {
  const { id: adId, name, kind, target, status, dailyBudget, schedule, spendToday, spendTotal, keyResult, createdAt, version } = row
  return { id: adId, name, kind, target, status, dailyBudget, schedule, spendToday, spendTotal, keyResult, orders: 2, ordersValue: brl(25000), resultsUpdatedAt: '2026-12-04T15:00:00Z', createdAt, version }
}

const days = [
  { day: '2026-12-02', spend: brl(2500), reach: 900, impressions: 2100, clicks: 210, conversations: 0, leads: 0 },
  { day: '2026-12-03', spend: brl(2400), reach: 950, impressions: 2000, clicks: 190, conversations: 0, leads: 0 },
]

function full(row: Row, limited: boolean): Record<string, unknown> {
  return {
    ...summary(row),
    photo: { source: 'catalog', photoId, url: 'http://localhost:4173/favicon.ico', expiresAt: '2026-12-04T18:00:00Z' },
    text: 'Banco de couro feito sob medida. Chega em 15 dias.',
    area: { cityKey: '2490299', cityName: 'Manaus', region: 'Amazonas', radiusKm: 10 },
    totals: { spend: brl(9450), reach: 5400, impressions: 12000, clicks: 1234, conversations: 0, leads: 0, orders: 2, ordersValue: brl(25000) },
    results: { from: '2026-11-05', to: '2026-12-04', days, totals: { spend: brl(4900), impressions: 4100, clicks: 400, conversations: 0, leads: 0, orders: 1, ordersValue: brl(10000) } },
    resultsUpdatedAt: '2026-12-04T15:00:00Z',
    budgetChangesLeft: limited ? 0 : 4,
    ...(limited ? { nextBudgetChangeAt: '2026-12-04T17:40:00Z' } : {}),
    createdBy: ana,
    updatedAt: '2026-12-04T15:00:00Z',
  }
}

const seeded = (n: number, over: Record<string, unknown>): Row =>
  ({
    id: id(0xa000 + n),
    name: 'Banco Scrambler',
    kind: 'traffic',
    target: { kind: 'item', id: itemId, name: 'Banco de couro Scrambler' },
    status: 'active',
    dailyBudget: brl(2500),
    schedule: { start: '2026-12-01', end: '2026-12-20' },
    spendToday: brl(1830),
    spendTotal: brl(9450),
    keyResult: { metric: 'clicks', count: 1234 },
    createdAt: '2026-11-30T12:00:00Z',
    version: 3,
    ...over,
  }) as Row

/** mockAnuncios answers the API for the signed-in Dono (or the Admin, or the Funcionário): the session, the store's settings, the catalog, Meta and the ads. */
export async function mockAnuncios(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const mock: Mock = {
    ads: [
      seeded(1, {}),
      seeded(2, { name: 'Conversa Kit', kind: 'whatsapp', status: 'paused', target: { kind: 'build' }, keyResult: { metric: 'conversations', count: 12 } }),
    ],
    creates: [],
    actions: [],
    budgetLimit: false,
  }
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions: permissions[role], memberships: [{ tenant: store, role, status: 'active' }] }
  const find = (adId: string) => mock.ads.find((row) => row.id === adId)

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const search = new URL(request.url()).searchParams

    if (path === '/settings') {
      return route.fulfill({
        json: {
          stockEnabled: false,
          productionEnabled: false,
          purchaseBeforeDeposit: false,
          asksDeposit: true,
          depositPercent: 50,
          assemblyDays: 3,
          safetyMarginDays: 2,
          whatsappPhone: null,
          timeZone: 'America/Manaus',
          currency: 'BRL',
          statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
          version: 1,
        },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/today') return route.fulfill({ json: { today: '2026-12-04', counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false } })
    if (path === '/ads/meta/connection') return route.fulfill({ json: { state: 'connected', page: { id: '1001', name: 'Alta RPM Acessórios' }, adAccount: { id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' }, dataset: { id: '9001', name: 'Dataset' } } })
    if (path === '/portal') return route.fulfill({ json: { published: true, address: 'https://altarpm.encomendo.com.br', cover: { url: 'http://localhost:4173/favicon.ico', expiresAt: '2026-12-04T18:00:00Z' } } })
    if (path === '/catalog/items' && method === 'GET') {
      return route.fulfill({ json: { items: [{ id: itemId, name: 'Banco de couro Scrambler', categoryId: null, sourcingMode: 'to_order', price: brl(45000), priceOnRequest: false, readyDays: 15, mainSupplierName: null, published: true, archived: false, cover: null, version: 3 }] } })
    }
    if (path === `/catalog/items/${itemId}`) {
      return route.fulfill({
        json: {
          id: itemId,
          name: 'Banco de couro Scrambler',
          photos: [
            { id: photoId, url: 'http://localhost:4173/favicon.ico', expiresAt: '2026-12-04T18:00:00Z', position: 0 },
            { id: id(302), url: 'http://localhost:4173/favicon.ico', expiresAt: '2026-12-04T18:00:00Z', position: 1 },
          ],
        },
      })
    }
    if (path === '/ads/meta/minimum-budget') {
      const plan = search.has('end') ? { plan: { days: 20, total: brl(50000) } } : {}
      return route.fulfill({ json: { minimum: brl(600), ...plan } })
    }
    if (path === '/ads/meta/cities') {
      return route.fulfill({ json: { items: [{ key: '2490299', name: 'Manaus', region: 'Amazonas' }, ...(search.has('q') ? [{ key: '2490300', name: 'Manacapuru', region: 'Amazonas' }] : [])] } })
    }
    if (path === '/ads' && method === 'GET') {
      const status = search.get('status')
      return route.fulfill({ json: { items: mock.ads.filter((row) => status === null || row.status === status).map(summary) } })
    }
    if (path === '/ads' && method === 'POST') {
      const body = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>
      mock.creates.push({ key: request.headers()['idempotency-key'] ?? null, body })
      const created = seeded(9, { name: body.name, kind: body.kind, status: 'in_review', dailyBudget: body.dailyBudget, schedule: body.schedule, spendToday: brl(0), spendTotal: brl(0), version: 1, keyResult: { metric: 'clicks', count: 0 } })
      mock.ads.unshift(created)
      return route.fulfill({ status: 201, json: full(created, false) })
    }
    const match = /^\/ads\/([^/]+)(?:\/(pause|resume|end|budget|submit|discard))?$/.exec(path)
    if (match !== null) {
      const row = find(match[1] ?? '')
      if (row === undefined) return problem(route, 404, 'not_found', 'Não encontrado')
      const action = match[2]
      if (action === undefined) return route.fulfill({ json: full(row, false) })
      if (action === 'budget') {
        if (mock.budgetLimit) return problem(route, 409, 'budget_change_limit', 'A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às 13:40.', { retryAt: '2026-12-04T17:40:00Z' })
        row.dailyBudget = (JSON.parse(request.postData() ?? '{}') as { dailyBudget: unknown }).dailyBudget
        row.version += 1
        mock.actions.push('budget')
        return route.fulfill({ json: full(row, false) })
      }
      mock.actions.push(action)
      row.status = { pause: 'paused', resume: 'active', end: 'ended', submit: 'in_review', discard: 'draft' }[action] ?? row.status
      row.version += 1
      return action === 'discard' ? route.fulfill({ status: 204 }) : route.fulfill({ json: full(row, false) })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
