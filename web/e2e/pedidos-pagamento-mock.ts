import type { Page, Route } from '@playwright/test'

// The API of "Pagar ao fazer o pedido" in the admin (ADR 0046): Configurações ›
// Prazos e sinal, the Pedidos list with its chip "Aguardando pagamento" and the
// order screen of an order that waits for its payment, for the specs that run
// against `vite preview` with no backend (pedidos-pagamento.mock.spec.ts and
// phone-pedidos-pagamento.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml. The settings and the order are kept in memory, so a
// save or a release shows on the next read, and every write is recorded.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

const statuses = [
  { key: 'rascunho', label: 'Rascunho', clientLabel: 'Pedido recebido', phase: 'draft' },
  { key: 'aguardando_sinal', label: 'Aguardando sinal', clientLabel: 'Aguardando sinal', phase: 'awaiting_deposit' },
  { key: 'montagem', label: 'Em montagem', clientLabel: 'Montando o seu pedido', phase: 'assembling' },
  { key: 'entregue', label: 'Entregue', clientLabel: 'Entregue', phase: 'handed_over' },
]
const workflow = { id: id(1), version: 1, name: 'Encomenda com montagem', statuses }
const waiting = statuses[1]
const joao = { id: id(101), name: 'João Pereira', phone: '5592991234567' }

/** Options changes what the mock starts with. */
export interface Options {
  role?: 'owner' | 'admin' | 'staff'
  /** available is `paysAtCheckoutAvailable`: true, false, or left out while Asaas is off on the server. */
  available?: boolean
  /** stored is `paysAtCheckout`. */
  stored?: boolean
  /** suggested is `paysAtCheckoutSuggested`. */
  suggested?: boolean
  /** asksDeposit is "Pedir sinal". */
  asksDeposit?: boolean
}

/** Mock is what a spec can look at after the screens called the API. */
export interface Mock {
  /** saves are the bodies of every save of the settings. */
  saves: Record<string, unknown>[]
  /** releases are the bodies of every "Liberar sem o pagamento". */
  releases: Record<string, unknown>[]
  /** lists are the `scope` of every read of the order list, null for none. */
  lists: (string | null)[]
}

const permissionsOf = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'settings:read', 'settings:write', 'payment:account', 'shipping:connect', 'shipping:fee'],
  admin: ['order:read', 'order:write', 'order:manage', 'settings:read'],
  staff: ['order:read', 'order:write', 'settings:read'],
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

/** orderUrl is the order screen of the order that waits for its payment. */
export const orderUrl = `/pedidos/${id(201)}`

/** mockPedidosPagamento answers the API for one signed-in member of a store with one order awaiting its payment and one in the flow. */
export async function mockPedidosPagamento(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const mock: Mock = { saves: [], releases: [], lists: [] }
  const settingsState = {
    asksDeposit: options.asksDeposit ?? true,
    paysAtCheckout: options.stored ?? false,
    suggested: options.suggested === true,
    version: 7,
  }
  // The deadline is a fixed instant: 15:30 of a Sunday in the store's zone.
  const checkout = { state: 'awaiting', kind: 'balance', amount: brl(129990), expiresAt: '2026-12-06T18:30:00Z' }
  let orderCheckout: Record<string, unknown> = checkout
  let current = waiting
  let version = 1

  const settings = () => ({
    stockEnabled: false,
    productionEnabled: false,
    purchaseBeforeDeposit: false,
    asksDeposit: settingsState.asksDeposit,
    ...(options.available === undefined ? {} : { paysAtCheckout: settingsState.paysAtCheckout, paysAtCheckoutAvailable: options.available }),
    ...(options.available === true && settingsState.suggested ? { paysAtCheckoutSuggested: true } : {}),
    depositPercent: 50,
    assemblyDays: 3,
    safetyMarginDays: 2,
    whatsappPhone: null,
    timeZone: 'America/Sao_Paulo',
    currency: 'BRL',
    statusWorkflow: workflow,
    version: settingsState.version,
  })

  const order = () => ({
    id: id(201),
    number: 'P-0231',
    origin: 'store',
    customer: { id: joao.id, name: joao.name, phone: joao.phone, whatsappUrl: `https://wa.me/${joao.phone}` },
    status: current,
    workflow,
    moves: [],
    lines: [{ id: id(401), kit: null, price: brl(129990), itemIds: [id(301)] }],
    items: [{ id: id(301), lineId: id(401), catalogItemId: id(501), name: 'Banco de couro Scrambler', sourcingMode: 'to_order', quantity: 1, unitPrice: brl(129990), options: [], status: 'to_buy', check: null, expectedDate: '2026-12-08', arrivedOn: null, arrived: false, alerts: [], nextMoves: [] }],
    handover: 'pickup',
    address: null,
    subtotal: brl(129990),
    freight: brl(0),
    discount: brl(0),
    total: brl(129990),
    depositPercent: 0,
    depositDue: brl(0),
    depositOwed: brl(0),
    depositPaid: false,
    paid: brl(0),
    balanceDue: brl(129990),
    refundDue: brl(0),
    released: false,
    payments: [],
    releaseDate: null,
    deliveryDate: '2026-12-13',
    deliveryDateChanged: false,
    arrivalLimit: '2026-12-10',
    assemblyDays: 3,
    safetyMarginDays: 2,
    editable: 'free',
    checkout: orderCheckout,
    createdAt: '2026-12-05T18:30:00Z',
    version,
  })

  const awaitingRow = () => ({ id: id(201), number: 'P-0231', origin: 'store', awaitingPayment: true, customer: { id: joao.id, name: joao.name }, status: waiting, itemsReady: 0, itemsTotal: 1, deliveryDate: '2026-12-13', total: brl(129990), balanceDue: brl(129990), alerts: [] })
  const flowRow = () => ({ id: id(202), number: 'P-0230', customer: { id: id(102), name: 'Maria Souza' }, status: statuses[2], itemsReady: 0, itemsTotal: 1, deliveryDate: '2026-12-11', total: brl(50000), balanceDue: brl(25000), alerts: [] })

  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions: permissionsOf[role], memberships: [{ tenant: store, role, status: 'active' }] }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = () => JSON.parse(request.postData() ?? '{}') as Record<string, unknown>

    if (path === '/settings' && method === 'GET') return route.fulfill({ json: settings() })
    if (path === '/settings' && method === 'PUT') {
      const sent = body()
      mock.saves.push(sent)
      settingsState.asksDeposit = sent.asksDeposit !== false
      if (typeof sent.paysAtCheckout === 'boolean') {
        settingsState.paysAtCheckout = sent.paysAtCheckout
        // Any answer ends the suggestion, as the server's null becomes a choice.
        settingsState.suggested = false
      }
      settingsState.version += 1
      return route.fulfill({ json: settings() })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/status-workflows') return route.fulfill({ json: { items: [workflow] } })
    if (path === '/production/stages') return route.fulfill({ json: { stages: [], version: 0 } })
    if (path === '/payments/account') {
      if (options.available === undefined) return problem(route, 404, 'not_found', 'Não encontrado')
      return route.fulfill({
        json: { exists: true, id: id(7001), state: options.available ? 'approved' : 'under_review', approved: options.available, anticipation: false, anticipationAvailable: options.available, installmentCost: 'store', ownRates: options.available, termsAccepted: 1, termsCurrent: 1, termsLabel: '2026-12-02', needsTerms: false, minimum: brl(500), anticipationCost: null, anticipationEstimate: null, feeBasisPoints: 100, anticipationPayer: 'store' },
      })
    }
    if (path === '/payments/fees') return route.fulfill({ json: { items: [] } })
    if (path === '/shipping/settings') return route.fulfill({ json: { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: brl(0) }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } } })
    if (path === '/shipping/posting-fee') return route.fulfill({ json: { postingFee: { basisPoints: 0, fixed: brl(0) }, version: 1 } })
    if (path === '/today') return route.fulfill({ json: { truncated: false, today: '2026-12-05', counts: { active: 1, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [] } })
    if (path === '/purchasing/today') return route.fulfill({ json: { toSend: 0, needs: [] } })
    if (path === '/orders' && method === 'GET') {
      const scope = url.searchParams.get('scope')
      mock.lists.push(scope)
      return route.fulfill({ json: { items: scope === 'awaiting_payment' ? [awaitingRow()] : [flowRow()] } })
    }
    if (path === `/orders/${id(201)}` && method === 'GET') return route.fulfill({ json: order() })
    if (path === `/orders/${id(201)}/history`) return route.fulfill({ json: { items: [{ kind: 'created', at: '2026-12-05T18:30:00Z', by: null, origin: 'store', checkout: true }] } })
    if (path === `/orders/${id(201)}/charges`) return problem(route, 404, 'not_found', 'Não encontrado')
    if (path === `/purchasing/orders/${id(201)}/lines`) return route.fulfill({ json: { items: [] } })
    if (path === `/orders/${id(201)}/release`) {
      mock.releases.push(body())
      version += 1
      orderCheckout = { ...checkout, state: 'released' }
      current = statuses[2] ?? waiting
      return route.fulfill({ json: order() })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
