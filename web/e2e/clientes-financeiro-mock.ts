import type { Page, Route } from '@playwright/test'

// The API of Clientes and Financeiro for the specs that run against `vite preview`,
// with no backend (clientes-financeiro.mock.spec.ts and
// phone-clientes-financeiro.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tags `customers` and `finance`. The customer list
// honours the `q` search, so "Nenhum cliente encontrado." and the way back from
// it can be walked; the finance summary honours `from` and `to`, so a spec can
// change the period and see that "A receber" does not move. Every read of the
// summary and of the list is recorded for the spec to look at.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Iron Garage', slug: 'irongarage' }
const owner = { id: id(0x9e), name: 'Berg', email: 'berg@irongarage.com.br' }
const money = (cents: number) => ({ cents, currency: 'BRL' })

const customers = [
  { id: id(301), name: 'Marina Azevedo', phone: '5592988000142', orders: 1, lastOrderAt: '2026-12-05T15:00:00Z' },
  { id: id(302), name: 'Rafael Nogueira', phone: '5592988000276', orders: 1, lastOrderAt: '2026-12-04T15:00:00Z' },
  { id: id(303), name: 'Maria Aparecida dos Santos Albuquerque de Vasconcelos Filho', phone: '5592988000999', orders: 0 },
]

const status = { key: 'montagem', label: 'Em montagem', clientLabel: 'Montando o seu pedido', phase: 'assembling' }
const order = (n: number, number: string, customer: { id: string; name: string }, deliveryDate: string, balance: number) => ({
  id: id(n),
  number,
  customer: { id: customer.id, name: customer.name },
  status,
  itemsReady: 0,
  itemsTotal: 2,
  deliveryDate,
  total: money(balance * 2),
  balanceDue: money(balance),
  alerts: [],
})

/** Mock is what a spec can look at after the screens called the API. */
export interface Mock {
  /** lists are the queries of every read of the customer list. */
  lists: URL[]
  /** summaries are the queries of every read of the finance summary. */
  summaries: URL[]
}

/** Options changes what the mock starts with. */
export interface Options {
  /** role signs in as the Dono (the default) or the Visualizador, who reads Clientes without "Novo cliente". */
  role?: 'owner' | 'viewer'
  /** margins gives the period a delivered order with its margin, so the table has rows. */
  margins?: boolean
}

const permissions = {
  owner: ['order:read', 'order:write', 'customer:write', 'customer:document', 'finance:read', 'settings:read', 'settings:write', 'catalog:read'],
  viewer: ['order:read'],
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

const norm = (text: string) => text.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase()

/** mockClientesFinanceiro answers the API for the signed-in Dono (or the Visualizador): the session, the settings, the customers and the finance summary. */
export async function mockClientesFinanceiro(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const mock: Mock = { lists: [], summaries: [] }
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: owner, tenant: store, role, permissions: permissions[role], memberships: [{ tenant: store, role, status: 'active' }] }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')

    if (path === '/settings') {
      return route.fulfill({
        json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, asksDeposit: true, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] }, version: 1 },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/today') return route.fulfill({ json: { today: '2026-12-05', counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false } })
    if (path === '/status-workflows') return route.fulfill({ json: { items: [] } })
    if (path === '/production/stages') return route.fulfill({ json: { stages: [], version: 0 } })

    if (path === '/customers' && request.method() === 'GET') {
      mock.lists.push(url)
      const q = url.searchParams.get('q') ?? ''
      const found = customers.filter((one) => norm(one.name).includes(norm(q)) || (/^\d+$/.test(q) && one.phone.includes(q)))
      return route.fulfill({ json: { items: found } })
    }
    const one = customers.find((customer) => path === `/customers/${customer.id}`)
    if (one !== undefined) return route.fulfill({ json: { id: one.id, name: one.name, phone: one.phone, email: null, notes: '', addresses: [], document: { kind: 'cpf', value: '52998224725' }, version: 1 } })
    if (path === '/orders') return route.fulfill({ json: { items: [order(211, 'P-0002', customers[0] ?? owner, '2026-12-14', 1263)] } })

    if (path === '/finance/summary') {
      mock.summaries.push(url)
      const margins = options.margins === true
      return route.fulfill({
        json: {
          from: url.searchParams.get('from') ?? '',
          to: url.searchParams.get('to') ?? '',
          received: margins
            ? { total: money(123450), byKind: [{ key: 'deposit', total: money(80000) }, { key: 'balance', total: money(43450) }], byMethod: [{ key: 'pix', online: false, total: money(90000) }, { key: 'dinheiro', online: false, total: money(33450) }], cardSurcharge: money(0) }
            : { total: money(0), byKind: [], byMethod: [], cardSurcharge: money(0) },
          toReceive: { total: money(3708), orders: 2, list: [order(212, 'P-0001', customers[1] ?? owner, '2026-12-13', 2445), order(211, 'P-0002', customers[0] ?? owner, '2026-12-14', 1263)] },
          toRefund: [],
          margins: margins
            ? [
                { orderId: id(203), number: 'P-0231', customerName: 'Rafael Nogueira', handedOverOn: '2026-11-20', total: money(129990), cost: money(90000), margin: { cents: 39990, basisPoints: 3076 } },
                { orderId: id(204), number: 'P-0232', customerName: 'Marina Azevedo', handedOverOn: '2026-11-22', total: money(50000), cost: null, margin: null },
              ]
            : [],
          marginsTotal: margins ? { total: money(179990), cost: money(90000), margin: { cents: 39990, basisPoints: 3076 } } : { total: money(0), cost: money(0), margin: null },
          truncated: false,
        },
      })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
