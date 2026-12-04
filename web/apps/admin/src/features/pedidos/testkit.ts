import type { HistoryEntry, Item, ItemSummary, Kit, KitSummary, Order, OrderPurchase, OrderShipments, ProductionJobState, Quote } from '@encomendo/api'
import { http, HttpResponse } from 'msw'
import type { SetupServer } from 'msw/node'

import { brl, encomendaMontagem, orderProblem, settingsUsing } from '../../testing/orders'

// Fixtures and handlers the Pedidos tests share: a small catalog (a kit with
// a swappable item, loose items, a required option) and a quote whose figures
// are deliberately not the sum of anything, so a screen that added them up
// would show the difference.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

export const bancoId = id(501)
export const guidaoId = id(502)
export const guidaoAltoId = id(503)
export const farolId = id(504)
export const kitId = id(601)

function item(itemId: string, name: string, cents: number, overrides: Partial<Item> = {}): Item {
  return {
    id: itemId,
    name,
    description: '',
    categoryId: null,
    sourcingMode: 'to_order',
    price: brl(cents),
    priceOnRequest: false,
    productionDays: null,
    readyDays: 10,
    mainSupplier: null,
    backupSupplier: null,
    attributeValueIds: [],
    options: [],
    photos: [],
    published: true,
    archived: false,
    version: 1,
    asksDeposit: true,
    ...overrides,
  }
}

export const corOption: Item['options'][number] = {
  id: id(701),
  name: 'Cor',
  required: true,
  choices: [
    { id: id(711), label: 'Preto', extraPrice: brl(0), extraDays: 0 },
    { id: id(712), label: 'Marrom', extraPrice: brl(5000), extraDays: 2 },
  ],
}

export const banco = item(bancoId, 'Banco de couro Scrambler', 45000, { options: [corOption] })
export const guidao = item(guidaoId, 'Guidão baixo', 30000)
export const guidaoAlto = item(guidaoAltoId, 'Guidão alto', 32000)
export const farol = item(farolId, 'Farol LED', 12000)
export const catalogItems: Item[] = [banco, guidao, guidaoAlto, farol]

export const kit: Kit = {
  id: kitId,
  name: 'Kit Scrambler',
  description: '',
  price: brl(70000),
  priceOnRequest: false,
  singleItemsTotal: brl(75000),
  discount: brl(5000),
  swapDiscount: 'keep',
  assemblyDays: null,
  safetyMarginDays: null,
  days: { slowestItem: 10, assembly: 3, safetyMargin: 2, total: 15 },
  items: [
    { itemId: bancoId, itemName: banco.name, quantity: 1, swappable: false, alternativeItemIds: [], unitPrice: brl(45000), readyDays: 10, archived: false },
    { itemId: guidaoId, itemName: guidao.name, quantity: 1, swappable: true, alternativeItemIds: [guidaoAltoId], unitPrice: brl(30000), readyDays: 10, archived: false },
  ],
  attributeValueIds: [],
  photos: [],
  published: true,
  archived: false,
  version: 1,
  asksDeposit: true,
}

/** summaryOf is the catalog list row of an item, as the item list answers it. */
export function summaryOf(source: Item): ItemSummary {
  return {
    id: source.id,
    name: source.name,
    categoryId: null,
    sourcingMode: source.sourcingMode,
    price: source.price,
    priceOnRequest: source.priceOnRequest,
    readyDays: source.readyDays,
    mainSupplierName: null,
    published: true,
    archived: false,
    cover: null,
    version: 1,
  }
}

const kitSummary: KitSummary = {
  id: kit.id,
  name: kit.name,
  itemCount: 2,
  price: kit.price,
  priceOnRequest: kit.priceOnRequest,
  singleItemsTotal: kit.singleItemsTotal,
  totalDays: 15,
  published: true,
  archived: false,
  cover: null,
  version: 1,
}

/**
 * quoteFor is a quote whose figures are not sums of the lines: a total that
 * is not the items plus the freight, and a deposit that is not half of it.
 * The screen must show them as they are.
 */
export function quoteFor(overrides: Partial<Quote> = {}): Quote {
  return {
    lines: [],
    subtotal: brl(111100),
    freight: brl(2200),
    discount: brl(300),
    total: brl(123400),
    refundDue: brl(0),
    depositPercent: 40,
    depositDue: brl(55500),
    noDepositDue: false,
    assemblyDays: 3,
    safetyMarginDays: 2,
    deliveryDate: '2026-12-20',
    daysAfterDeposit: 8,
    arrivalLimit: '2026-12-17',
    ...overrides,
  }
}

/** serveCatalog answers the catalog reads of the order form: lists by name, and one kit or item by id. */
export function serveCatalog(server: SetupServer): void {
  server.use(
    http.get('*/api/v1/admin/catalog/kits', ({ request }) => {
      const q = new URL(request.url).searchParams.get('q')?.toLowerCase() ?? ''
      return HttpResponse.json({ items: [kitSummary].filter((found) => found.name.toLowerCase().includes(q)) })
    }),
    http.get('*/api/v1/admin/catalog/kits/:id', ({ params }) => (params.id === kit.id ? HttpResponse.json(kit) : orderProblem('not_found'))),
    http.get('*/api/v1/admin/catalog/items', ({ request }) => {
      const q = new URL(request.url).searchParams.get('q')?.toLowerCase() ?? ''
      return HttpResponse.json({ items: catalogItems.map(summaryOf).filter((found) => found.name.toLowerCase().includes(q)) })
    }),
    http.get('*/api/v1/admin/catalog/items/:id', ({ params }) => {
      const found = catalogItems.find((candidate) => candidate.id === params.id)
      return found === undefined ? orderProblem('not_found') : HttpResponse.json(found)
    }),
  )
}

/** Call is one request the order screen made: what it sent. */
export interface Call {
  body: Record<string, unknown>
  key: string | null
}

/** OrderState is what the order handlers answer, and what they recorded. */
export interface OrderState {
  order: Order
  history: HistoryEntry[]
  /** purchases is what purchasing knows of the order's bought items. */
  purchases: OrderPurchase[]
  /** production is whether the store uses Produção própria: the settings say so, and the order reads the board's jobs of its in-house items. */
  production: boolean
  /** jobs are what `getOrderProductionJobs` answers. */
  jobs: ProductionJobState[]
  /** shipments is what the order's Envio block reads; a store with no shipment and no Melhor Envio by default. */
  shipments: OrderShipments
  /** answers override what a write answers, by name: advance, release, move, defect, backup, payment, void, date, tracking, cancel, change, and for Envio code, removeCode, label, print, cancelLabel, whatsapp. */
  answers: Partial<Record<string, () => Response | Promise<Response>>>
  calls: Record<string, Call[]>
  /** timeZone is the store's. */
  timeZone: 'America/Sao_Paulo' | 'America/Manaus'
}

/** newOrderState starts the handlers of one order. */
export function newOrderState(order: Order): OrderState {
  return { order, history: [], purchases: [], production: false, jobs: [], shipments: { shipments: [], connection: 'none', melhorEnvioEnabled: true }, answers: {}, calls: {}, timeZone: 'America/Sao_Paulo' }
}

/**
 * serveOrder answers the order screen's calls: the order, the settings, the
 * history, and each write with the order as it stands (or with an override of
 * `state.answers`). Every write is recorded in `state.calls`, with its body
 * and Idempotency-Key.
 */
export function serveOrder(server: SetupServer, state: OrderState): void {
  async function write(name: string, request: Request, fallback: () => Response): Promise<Response> {
    const text = await request.text()
    const body = text === '' ? {} : (JSON.parse(text) as Record<string, unknown>)
    ;(state.calls[name] ??= []).push({ body, key: request.headers.get('Idempotency-Key') })
    return (await state.answers[name]?.()) ?? fallback()
  }
  const current = () => HttpResponse.json(state.order)
  server.use(
    http.get('*/readyz', () => HttpResponse.json({ status: 'ok' })),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { timeZone: state.timeZone, productionEnabled: state.production }))),
    http.get('*/api/v1/admin/orders/:id', () => HttpResponse.json(state.order)),
    http.get('*/api/v1/admin/orders/:id/history', () => HttpResponse.json({ items: state.history })),
    http.get('*/api/v1/admin/purchasing/orders/:id/lines', () => HttpResponse.json({ items: state.purchases })),
    http.get('*/api/v1/admin/production/orders/:id/jobs', () => HttpResponse.json({ jobs: state.jobs })),
    http.post('*/api/v1/admin/orders/:id/items/:itemId/stock-defect', ({ request }) => write('defect', request, current)),
    http.post('*/api/v1/admin/orders/:id/advance', ({ request }) => write('advance', request, current)),
    http.post('*/api/v1/admin/orders/:id/release', ({ request }) => write('release', request, current)),
    http.post('*/api/v1/admin/orders/:id/items/:itemId/move', ({ request }) => write('move', request, current)),
    http.post('*/api/v1/admin/orders/:id/items/:itemId/use-backup-supplier', ({ request }) => write('backup', request, current)),
    http.post('*/api/v1/admin/orders/:id/payments', ({ request }) => write('payment', request, () => HttpResponse.json(state.order, { status: 201 }))),
    http.post('*/api/v1/admin/orders/:id/payments/:paymentId/void', ({ request }) => write('void', request, current)),
    http.put('*/api/v1/admin/orders/:id/delivery-date', ({ request }) => write('date', request, () => HttpResponse.json({ order: state.order, whatsappUrl: 'https://wa.me/5592991234567?text=data' }))),
    http.post('*/api/v1/admin/orders/:id/tracking-link', ({ request }) => write('tracking', request, () => HttpResponse.json({ trackingUrl: 'https://altarpm.encomendo.com.br/p/novo', whatsappUrl: 'https://wa.me/5592991234567?text=link' }))),
    http.post('*/api/v1/admin/orders/:id/cancel', ({ request }) => write('cancel', request, current)),
    http.post('*/api/v1/admin/orders/:id/measurement/stop', ({ request }) => write('stopMeasurement', request, current)),
    http.get('*/api/v1/admin/orders/:id/shipments', () => HttpResponse.json(state.shipments)),
    http.post('*/api/v1/admin/orders/:id/shipments/label', ({ request }) => write('label', request, () => HttpResponse.json({ shipments: state.shipments.shipments }, { status: 201 }))),
    http.post('*/api/v1/admin/orders/:id/shipments', ({ request }) => write('code', request, () => HttpResponse.json({ order: state.order, shipment: state.shipments.shipments[0] }, { status: 201 }))),
    http.delete('*/api/v1/admin/orders/:id/shipments/:shipmentId', ({ request }) => write('removeCode', request, () => new HttpResponse(null, { status: 204 }))),
    http.post('*/api/v1/admin/orders/:id/shipments/:shipmentId/print', ({ request }) => write('print', request, () => HttpResponse.json({ url: 'https://melhorenvio.com.br/imprimir/1' }))),
    http.post('*/api/v1/admin/orders/:id/shipments/:shipmentId/cancel', ({ request }) => write('cancelLabel', request, () => HttpResponse.json(state.shipments.shipments[0]))),
    http.post('*/api/v1/admin/orders/:id/shipments/:shipmentId/whatsapp', ({ request }) => write('whatsapp', request, () => HttpResponse.json({ whatsappUrl: 'https://wa.me/5592991234567?text=codigo' }))),
  )
}
