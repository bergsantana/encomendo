import type { Page, Route } from '@playwright/test'

// The API of the order screen's "Envio", "Informar código de rastreio", "Comprar
// etiqueta", "Marcar como entregue" with a code, Novo pedido's "Calcular frete"
// and Compras' supplier codes, for the specs that run against `vite preview`
// with no backend (pedidos-envio.mock.spec.ts, phone-pedidos-envio.mock.spec.ts
// and phone-compras-rastreio.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `shipping` and the changed operations of ADR 0038.
// The order, its shipments and the pedido de compra are kept in memory, so a
// write shows on the next read, and every write is recorded for the spec. The
// real server is covered by milestone 11's real-stack flow (step 11.14).

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

const statuses = [
  { key: 'rascunho', label: 'Rascunho', clientLabel: 'Pedido recebido', phase: 'draft' },
  { key: 'montagem', label: 'Em montagem', clientLabel: 'Montando o seu pedido', phase: 'assembling' },
  { key: 'pronto', label: 'Pronto', clientLabel: 'Pronto para receber', phase: 'ready' },
  { key: 'enviado', label: 'Enviado', clientLabel: 'Enviado', phase: 'shipped' },
  { key: 'entregue', label: 'Entregue', clientLabel: 'Entregue', phase: 'handed_over' },
]
const workflow = { id: id(1), version: 1, name: 'Encomenda com montagem', statuses }

const cpf = { kind: 'cpf', masked: '***.982.247-**', value: '52998224725' }
const joao = { id: id(101), name: 'João Pereira', phone: '5592991234567', email: 'joao@example.com', notes: '', version: 1, document: cpf, addresses: [{ id: id(111), label: 'Casa', cep: '69057000', street: 'Rua das Palmeiras', number: '120', complement: '', district: 'Adrianópolis', city: 'Manaus', state: 'AM' }] }
const farolId = id(504)
const farol = { id: farolId, name: 'Farol LED', description: '', categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, productionDays: null, readyDays: 10, mainSupplier: null, backupSupplier: null, attributeValueIds: [], options: [], photos: [], published: true, archived: false, version: 1, asksDeposit: true }

const correios = { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/', siteHasCode: false }

/** Options changes what the mock starts with. */
export interface Options {
  role?: 'owner' | 'admin' | 'staff'
  /** statusKey is where the order is: `pronto` (ready, can buy a label), `enviado` (ADR 0041) or `entregue`. */
  statusKey?: 'montagem' | 'pronto' | 'enviado' | 'entregue'
  /** carrierFreight makes the order's frete a Melhor Envio option, which "Comprar etiqueta" needs. */
  carrierFreight?: boolean
  connection?: 'none' | 'connected' | 'needs_reconnect'
  /** needsDocument makes the first purchase ask for the recipient's CPF. */
  needsDocument?: boolean
  /** customerHasDocument is false for a customer saved before ADR 0042: Novo pedido then asks the CPF or CNPJ. It is true by default. */
  customerHasDocument?: boolean
  /** orderDocument gives the order its own CPF, so "Comprar etiqueta" never asks; `differs` adds the note of a store page order that typed another. */
  orderDocument?: false | 'same' | 'differs'
  /** shipments are the packages the order starts with. */
  shipments?: Record<string, unknown>[]
  /** needs are the carrier entries of Hoje's "Precisa de você" (ADR 0041), on the order the mock serves. */
  needs?: ('carrier_delivered' | 'carrier_undelivered' | 'shipped_long')[]
  /** supplierTracking is the supplier's code on the pedido de compra, when it has one. */
  supplierTracking?: boolean
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  labels: Record<string, unknown>[]
  codes: Record<string, unknown>[]
  advances: Record<string, unknown>[]
  shippingQuotes: Record<string, unknown>[]
  creates: Record<string, unknown>[]
  inTransit: Record<string, unknown>[]
  supplierCodes: Record<string, unknown>[]
}

const permissionsOf = { owner: ['order:read', 'order:write', 'order:manage', 'shipping:buy', 'shipping:connect', 'purchase:write', 'catalog:read', 'settings:read'], admin: ['order:read', 'order:write', 'order:manage', 'shipping:buy', 'purchase:write', 'catalog:read', 'settings:read'], staff: ['order:read', 'order:write', 'settings:read'] }

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

/** mockPedidosEnvio answers the API for one signed-in member, one delivery order and one pedido de compra. */
export async function mockPedidosEnvio(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'admin'
  const mock: Mock = { labels: [], codes: [], advances: [], shippingQuotes: [], creates: [], inTransit: [], supplierCodes: [] }
  // A copy: "Marcar como entregue" rewrites it, and the next spec in this worker must not start delivered.
  const current = { ...(statuses.find((candidate) => candidate.key === (options.statusKey ?? 'pronto')) ?? statuses[2]) }
  let shipments = options.shipments ?? []
  // The Dono's own figures, as the server sends them (ADR 0040): the "Remuneração por postagem" of a Melhor Envio
  // frete, and "Ganho no frete" once a label not cancelled exists. Fixed numbers: the screen only shows them.
  const ownerShipping = () => ({
    labelCostTotal: brl(2890),
    ...(options.carrierFreight === false ? {} : { postingFee: brl(530) }),
    ...(shipments.some((shipment) => shipment.kind === 'label' && shipment.state !== 'cancelled') ? { freightEarned: brl(610) } : {}),
  })
  // An order with its own document never asks for the recipient's CPF (ADR 0042).
  let askedDocument = options.needsDocument === true && !options.orderDocument
  // The customer as the API answers it: whole to the Dono and the Admin, none for one saved before ADR 0042.
  // An undefined document is left out of the JSON answer.
  const customer = options.customerHasDocument === false ? { ...joao, document: undefined } : joao
  let version = 1
  const orderId = id(201)
  const itemId = id(301)

  // What the API leaves in `moves` (ADR 0041): only a carrier order passes through Enviado, and a carrier order is handed over
  // by hand only by a role that manages orders; the tracking of a typed code never says delivered.
  const carrier = options.carrierFreight !== false
  const moves = () =>
    statuses.filter((status) => status.key !== current?.key && (carrier || status.phase !== 'shipped') && (!carrier || status.phase !== 'handed_over' || role !== 'staff'))
  const hasCode = () => shipments.some((shipment) => shipment.state !== 'cancelled' && shipment.tracking !== undefined)

  const order = () => ({
    id: orderId,
    number: 'P-0231',
    customer: { id: joao.id, name: joao.name, phone: joao.phone, whatsappUrl: `https://wa.me/${joao.phone}` },
    ...(options.orderDocument === undefined || options.orderDocument === false ? {} : { document: cpf, ...(options.orderDocument === 'differs' ? { documentDiffers: true } : {}) }),
    status: current,
    workflow,
    moves: moves(),
    lines: [{ id: id(401), kit: null, price: brl(12000), itemIds: [itemId] }],
    items: [{ id: itemId, lineId: id(401), catalogItemId: farolId, name: 'Farol LED', sourcingMode: 'to_order', quantity: 1, unitPrice: brl(12000), options: [], status: 'received', check: 'ok', expectedDate: '2026-12-05', arrivedOn: '2026-12-04', arrived: true, alerts: [], nextMoves: [] }],
    handover: 'delivery',
    address: joao.addresses[0],
    subtotal: brl(12000),
    freight: brl(3500),
    discount: brl(0),
    total: brl(15500),
    depositPercent: 50,
    depositDue: brl(6000),
    depositOwed: brl(6000),
    depositPaid: true,
    paid: brl(6000),
    balanceDue: brl(9500),
    refundDue: brl(0),
    released: true,
    payments: [],
    releaseDate: '2026-11-30',
    deliveryDate: '2026-12-12',
    deliveryDateChanged: false,
    arrivalLimit: '2026-12-09',
    assemblyDays: 3,
    safetyMarginDays: 2,
    editable: 'closed',
    createdAt: '2026-11-27T12:00:00Z',
    version,
    ...(options.carrierFreight === false ? {} : { shipping: { source: 'melhor_envio', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', price: brl(3500), days: 2, postalCode: '69057000', quotedAt: '2026-12-03T12:00:00Z', stale: false } }),
  })

  /** summary is the order as a row of Hoje and Pedidos. */
  const summary = () => ({ id: orderId, number: 'P-0231', customer: { id: joao.id, name: joao.name }, status: current, itemsReady: 1, itemsTotal: 1, deliveryDate: '2026-12-12', total: brl(15500), balanceDue: brl(9500), alerts: [] })

  const purchase = () => ({
    id: id(5001),
    number: 'C-0012',
    supplierId: id(7001),
    supplierName: 'Couros Paulista',
    sentAt: '2026-11-27T15:00:00Z',
    promisedDate: null,
    received: 0,
    total: 1,
    state: 'sent',
    sentBy: { id: ana.id, name: ana.name },
    whatsappUrl: 'https://wa.me/5511987654321',
    lines: [{ id: id(6001), name: 'Banco de couro', quantity: 1, choices: [], orderId, orderNumber: 'P-0231', orderItemId: itemId, arrivalLimit: '2026-12-09', expectedDate: '2026-12-05', status: 'sent', alerts: [], checkNote: '' }],
    canUndo: true,
    version,
    ...(options.supplierTracking === true ? { tracking: correios } : {}),
  })
  let supplierTracking: Record<string, unknown> | undefined = options.supplierTracking === true ? correios : undefined
  let purchaseState = 'sent'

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
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = () => JSON.parse(request.postData() ?? '{}') as Record<string, unknown>

    if (path === '/settings') {
      return route.fulfill({ json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: workflow, version: 1 } })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/today') return route.fulfill({ json: { truncated: false, today: '2026-12-03', counts: { active: 1, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 1 }, needsYou: (options.needs ?? []).map((kind) => ({ kind, order: summary(), ...(kind === 'carrier_undelivered' ? {} : { days: kind === 'shipped_long' ? 9 : 1 }) })), upcoming: [] } })
    if (path === '/purchasing/today') return route.fulfill({ json: { toSend: 0, needs: [] } })
    if (path === `/orders/${orderId}` && method === 'GET') return route.fulfill({ json: order() })
    if (path === `/orders/${orderId}/history`) return route.fulfill({ json: { items: [] } })
    if (path === `/orders/${orderId}/charges`) return problem(route, 404, 'not_found', 'Não encontrado')
    if (path === `/purchasing/orders/${orderId}/lines`) return route.fulfill({ json: { items: [] } })
    if (path === `/orders/${orderId}/advance`) {
      const sent = body()
      mock.advances.push(sent)
      const target = statuses.find((candidate) => candidate.key === sent.to)
      if (target === undefined) return problem(route, 409, 'invalid_transition', 'Este pedido não pode ir para este status.')
      if (target.phase === 'shipped' && !carrier) return problem(route, 409, 'shipped_not_applicable', 'Só pedidos com frete por transportadora passam por Enviado.')
      if (target.phase === 'shipped' && !hasCode()) return problem(route, 409, 'guard_failed', 'O pedido não pode avançar ainda.', { guard: 'tracking_code_missing' })
      version += 1
      Object.assign(current ?? {}, target)
      if (sent.shipment !== undefined) shipments = [{ id: id(902), kind: 'typed', state: 'posted', carrier: (sent.shipment as { carrier: string }).carrier, carrierName: 'Correios', events: [], createdAt: '2026-12-03T14:00:00Z', tracking: correios }]
      return route.fulfill({ json: order() })
    }
    if (path === `/orders/${orderId}/shipments` && method === 'GET') return route.fulfill({ json: { shipments, connection: options.connection ?? 'connected', melhorEnvioEnabled: true, ...(role === 'owner' ? ownerShipping() : {}) } })
    if (path === `/orders/${orderId}/shipments` && method === 'POST') {
      const sent = body()
      mock.codes.push(sent)
      version += 1
      const added = { id: id(902), kind: 'typed', state: 'posted', carrier: 'correios', carrierName: 'Correios', events: [], createdAt: '2026-12-03T14:00:00Z', tracking: correios }
      shipments = [...shipments, added]
      // A typed code on a carrier order in Pronto moves it to Enviado, as the caller (ADR 0041, answer 6).
      const shipped = statuses.find((candidate) => candidate.phase === 'shipped')
      if (carrier && current?.phase === 'ready' && shipped !== undefined) Object.assign(current, shipped)
      return route.fulfill({ status: 201, json: { order: order(), shipment: added } })
    }
    if (path === `/orders/${orderId}/shipments/label`) {
      const sent = body()
      mock.labels.push(sent)
      if (askedDocument && sent.recipientDocument === undefined) {
        askedDocument = false
        return problem(route, 400, 'invalid', 'Dados inválidos', { errors: [{ field: 'recipientDocument', message: 'Informe o CPF de quem recebe. Esta transportadora pede.' }] })
      }
      const bought = { id: id(901), kind: 'label', state: 'generated', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', events: [], createdAt: '2026-12-03T13:00:00Z', ...(role === 'owner' ? { labelCost: brl(2890) } : {}) }
      shipments = [bought]
      return route.fulfill({ status: 201, json: { shipments, ...(role === 'owner' ? { labelCostTotal: brl(2890) } : {}) } })
    }
    if (path.endsWith('/print')) return route.fulfill({ json: { url: 'https://sandbox.melhorenvio.test/imprimir/1' } })
    if (path.endsWith('/whatsapp')) return route.fulfill({ json: { whatsappUrl: 'https://wa.me/5592991234567?text=codigo' } })
    if (path === '/orders/shipping-quote') {
      mock.shippingQuotes.push(body())
      return route.fulfill({
        json: {
          options: [
            { id: 'rule:1', source: 'table', serviceName: 'Entrega local', price: brl(0), days: 0, free: true },
            { id: 'me:pac', source: 'melhor_envio', carrier: 'correios', carrierName: 'Correios', serviceName: 'PAC', price: brl(2200), days: 6, free: false },
            { id: 'me:sedex', source: 'melhor_envio', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', price: brl(3500), days: 2, free: false },
          ],
          melhorEnvio: 'ok',
          hasTable: true,
        },
      })
    }
    if (path === '/orders/quote') {
      const terms = (body().terms ?? {}) as { freightCents?: number }
      const freight = terms.freightCents ?? 0
      return route.fulfill({
        json: { lines: [], subtotal: brl(12000), freight: brl(freight), discount: brl(0), total: brl(12000 + freight), refundDue: brl(0), depositPercent: 50, depositDue: brl(6000), noDepositDue: false, assemblyDays: 3, safetyMarginDays: 2, deliveryDate: '2026-12-20', daysAfterDeposit: 8, arrivalLimit: '2026-12-17' },
      })
    }
    if (path === '/orders' && method === 'POST') {
      mock.creates.push(body())
      return route.fulfill({ status: 201, json: { order: order(), trackingUrl: 'https://altarpm.encomendo.com.br/p/t' } })
    }
    if (path === '/customers') return route.fulfill({ json: { items: [{ id: joao.id, name: joao.name, phone: joao.phone, orders: 1 }] } })
    if (path === `/customers/${joao.id}`) return route.fulfill({ json: customer })
    if (path === '/catalog/items') return route.fulfill({ json: { items: [{ id: farolId, name: farol.name, categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, readyDays: 10, mainSupplierName: null, published: true, archived: false, cover: null, version: 1 }] } })
    if (path === `/catalog/items/${farolId}`) return route.fulfill({ json: farol })
    if (path === '/catalog/kits') return route.fulfill({ json: { items: [] } })
    if (path === '/purchasing/to-buy') return route.fulfill({ json: { suppliers: [], restock: [] } })
    if (path === '/purchasing/notices') return route.fulfill({ json: { items: [] } })
    if (path === '/purchasing/supplier-orders' && method === 'GET') {
      return route.fulfill({ json: { items: [{ id: id(5001), number: 'C-0012', supplierName: 'Couros Paulista', sentAt: '2026-11-27T15:00:00Z', promisedDate: null, received: 0, total: 1, state: purchaseState, ...(supplierTracking === undefined ? {} : { tracking: supplierTracking }) }] } })
    }
    if (path === `/purchasing/supplier-orders/${id(5001)}` && method === 'GET') return route.fulfill({ json: { ...purchase(), state: purchaseState, ...(supplierTracking === undefined ? {} : { tracking: supplierTracking }) } })
    if (path === `/purchasing/supplier-orders/${id(5001)}/in-transit`) {
      const sent = body()
      mock.inTransit.push(sent)
      version += 1
      purchaseState = 'in_transit'
      if (sent.tracking !== undefined) supplierTracking = { ...correios, carrier: (sent.tracking as { carrier: string }).carrier, trackingCode: (sent.tracking as { trackingCode: string }).trackingCode }
      return route.fulfill({ json: { ...purchase(), state: purchaseState, ...(supplierTracking === undefined ? {} : { tracking: supplierTracking }) } })
    }
    if (path === `/purchasing/supplier-orders/${id(5001)}/tracking`) {
      const sent = body()
      mock.supplierCodes.push(sent)
      version += 1
      supplierTracking = sent.tracking === undefined ? undefined : { ...correios, trackingCode: (sent.tracking as { trackingCode: string }).trackingCode }
      return route.fulfill({ json: { ...purchase(), state: purchaseState, ...(supplierTracking === undefined ? {} : { tracking: supplierTracking }) } })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  await page.context().route('https://sandbox.melhorenvio.test/**', (route) => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Etiqueta</title><h1>Etiqueta</h1>' }))
  return mock
}

/** orderUrl is the order screen the mock serves. */
export const orderUrl = `/pedidos/${id(201)}`
/** purchaseUrl is the pedido de compra screen the mock serves. */
export const purchaseUrl = `/compras/pedidos/${id(5001)}`
