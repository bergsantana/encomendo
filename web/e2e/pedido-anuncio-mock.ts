import type { Page, Route } from '@playwright/test'

// The API of the order screen's "Veio do anúncio", the measuring record and
// "Parar a medição" (ADR 0043, phase 4), for the specs that run against `vite
// preview` with no backend (pedido-anuncio.mock.spec.ts and
// phone-pedido-anuncio.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml (`Order.fromAd`, `Order.measurement`,
// `stopOrderMeasurement`). The order is kept in memory, so the stop shows on
// the next read, and every stop is recorded for the spec. The real server is
// covered by phase 4's real-stack flow (step 18).

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

const statuses = [
  { key: 'aguardando', label: 'Aguardando sinal', clientLabel: 'Pedido recebido', phase: 'awaiting_deposit' },
  { key: 'montagem', label: 'Em montagem', clientLabel: 'Montando o seu pedido', phase: 'assembling' },
]
const workflow = { id: id(1), version: 1, name: 'Encomenda com montagem', statuses }
const joao = { id: id(101), name: 'João Pereira', phone: '5592991234567' }
const itemId = id(301)

/** adId is the ad the order came by. */
export const adId = id(0xa001)
/** orderUrl is the order screen the mock serves. */
export const orderUrl = `/pedidos/${id(201)}`

/** Options changes what the mock starts with. */
export interface Options {
  role?: 'owner' | 'admin' | 'staff' | 'viewer'
  /** via is how the order came by the ad: the store page with consent, or an Interessado's form. */
  via?: 'store_page' | 'lead_form' | 'none'
  /** adsOff answers the Meta connection with 404, as a server with Meta off does. */
  adsOff?: boolean
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  stops: number
}

const permissionsOf = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'ads:read', 'settings:read'],
  admin: ['order:read', 'order:write', 'order:manage', 'ads:read', 'settings:read'],
  staff: ['order:read', 'order:write', 'ads:read', 'settings:read'],
  viewer: ['order:read', 'settings:read'],
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

/** mockPedidoAnuncio answers the API for one signed-in member and one store page order that came by an ad. */
export async function mockPedidoAnuncio(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'admin'
  const via = options.via ?? 'store_page'
  const mock: Mock = { stops: 0 }
  let version = 1
  let fromAd: Record<string, unknown> | undefined = via === 'none' ? undefined : { id: adId, name: 'Banco Scrambler', via }
  let measurement: Record<string, unknown> | undefined = via === 'store_page' ? { acceptedAt: '2026-11-28T15:00:00Z' } : undefined
  const history: Record<string, unknown>[] = []

  const order = () => ({
    id: id(201),
    number: 'P-0231',
    customer: { id: joao.id, name: joao.name, phone: joao.phone, whatsappUrl: `https://wa.me/${joao.phone}` },
    status: statuses[0],
    workflow,
    moves: [statuses[1]],
    lines: [{ id: id(401), kit: null, price: brl(12000), itemIds: [itemId] }],
    items: [{ id: itemId, lineId: id(401), catalogItemId: id(504), name: 'Farol LED', sourcingMode: 'to_order', quantity: 1, unitPrice: brl(12000), options: [], status: 'planned', expectedDate: '2026-12-05', alerts: [], nextMoves: [] }],
    handover: 'pickup',
    subtotal: brl(12000),
    freight: brl(0),
    discount: brl(0),
    total: brl(12000),
    depositPercent: 50,
    depositDue: brl(6000),
    depositOwed: brl(6000),
    depositPaid: false,
    paid: brl(0),
    balanceDue: brl(12000),
    refundDue: brl(0),
    released: false,
    payments: [],
    deliveryDate: '2026-12-12',
    deliveryDateChanged: false,
    arrivalLimit: '2026-12-09',
    assemblyDays: 3,
    safetyMarginDays: 2,
    editable: 'open',
    origin: via === 'lead_form' ? 'admin' : 'store',
    contact: { name: joao.name, differsFromCustomer: false },
    createdAt: '2026-11-28T15:00:00Z',
    version,
    ...(fromAd === undefined ? {} : { fromAd }),
    ...(measurement === undefined ? {} : { measurement }),
  })

  const session = {
    accessToken: 'e2e-access',
    tokenType: 'Bearer',
    expiresIn: 900,
    user: ana,
    tenant: store,
    role,
    permissions: permissionsOf[role],
    memberships: [{ tenant: store, role, status: 'active' }],
  }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()

    if (path === '/settings') {
      return route.fulfill({ json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: workflow, version: 1 } })
    }
    if (path === '/ads/meta/connection') return options.adsOff === true ? problem(route, 404, 'not_found', 'Não encontrado') : route.fulfill({ json: { state: 'none' } })
    if (path === '/today') return route.fulfill({ json: { truncated: false, today: '2026-12-03', counts: { active: 1, awaitingDeposit: 1, withAlert: 0, dueIn7Days: 1 }, needsYou: [], upcoming: [] } })
    if (path === '/purchasing/today') return route.fulfill({ json: { toSend: 0, needs: [] } })
    if (path === `/orders/${id(201)}` && method === 'GET') return route.fulfill({ json: order() })
    if (path === `/orders/${id(201)}/history`) return route.fulfill({ json: { items: history } })
    if (path === `/orders/${id(201)}/charges`) return problem(route, 404, 'not_found', 'Não encontrado')
    if (path === `/purchasing/orders/${id(201)}/lines`) return route.fulfill({ json: { items: [] } })
    if (path === `/orders/${id(201)}/measurement/stop` && method === 'POST') {
      mock.stops += 1
      version += 1
      fromAd = undefined
      measurement = { acceptedAt: '2026-11-28T15:00:00Z', stoppedAt: '2026-11-30T10:30:00Z' }
      history.unshift({ kind: 'measurement_stopped', at: '2026-11-30T10:30:00Z', by: { id: ana.id, name: 'Ana' } })
      return route.fulfill({ json: order() })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
