import type { Item, ItemSummary, StockCountRequest, StockEntryRequest, StockItem, StockMovement, StockReview } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { item as catalogItem, problem, settings, summary } from '../catalogo/testkit'

/**
 * Fixtures and MSW handlers for Estoque, written from the contract
 * (docs/api/openapi.yaml, tag `inventory`): the answers are what the API will
 * send, and the handlers keep a small stock in memory so a write shows in the
 * next read, as it will on the real server. A test overrides one answer by
 * putting its own handler before these.
 */

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

export const tamanhoId = id(1101)
export const gravacaoId = id(1102)
export const camisetaId = id(1201)
export const canecaId = id(1202)
export const sizeChoices = { P: id(1301), M: id(1302), G: id(1303) }

/** stockItem is one item de estoque; the numbers are written out, as the API sends them. */
export function stockItem(overrides: Partial<StockItem> & Pick<StockItem, 'id' | 'name'>): StockItem {
  return {
    catalogItemId: canecaId,
    choices: [],
    onHand: 10,
    reserved: 2,
    available: 8,
    minQuantity: null,
    low: false,
    version: 3,
    ...overrides,
  }
}

const sizeChoice = (label: 'P' | 'M' | 'G') => ({ optionId: tamanhoId, choiceId: sizeChoices[label], name: 'Tamanho', label })

export const camisetaM = stockItem({ id: id(2001), name: 'Camiseta', catalogItemId: camisetaId, choices: [sizeChoice('M')], onHand: 10, reserved: 2, available: 8, minQuantity: 5 })
export const camisetaG = stockItem({ id: id(2002), name: 'Camiseta', catalogItemId: camisetaId, choices: [sizeChoice('G')], onHand: 3, reserved: 1, available: 2, minQuantity: 4, low: true, version: 5 })
export const caneca = stockItem({ id: id(2003), name: 'Caneca branca', catalogItemId: canecaId, onHand: 20, reserved: 0, available: 20, minQuantity: null, version: 2 })

/** movements of camisetaM, newest first, one of each kind the contract names. */
export const movements: StockMovement[] = [
  { id: id(3001), kind: 'consumption', quantity: -1, ref: 'P-0231', at: '2026-11-27T15:00:00Z', by: null },
  { id: id(3002), kind: 'receipt', quantity: 6, ref: 'C-0012', at: '2026-11-26T15:00:00Z', by: { id: id(1), name: 'Ana Souza' } },
  { id: id(3003), kind: 'adjustment', quantity: -2, reason: 'loss', note: 'Caixa molhada', at: '2026-11-25T15:00:00Z', by: { id: id(1), name: 'Ana Souza' } },
  { id: id(3004), kind: 'write_off', quantity: -1, ref: 'P-0200', at: '2026-11-24T15:00:00Z', by: { id: id(2), name: 'Bruno Lima' } },
  { id: id(3005), kind: 'entry', quantity: 8, at: '2026-11-23T15:00:00Z', by: { id: id(1), name: 'Ana Souza' } },
]

/** Catalog items of the store: two of origin Estoque and one bought to order, which Entrada never offers. */
export const catalogSummaries: ItemSummary[] = [
  summary({ id: camisetaId, name: 'Camiseta', sourcingMode: 'stock', mainSupplierName: 'Couros Paulista' }),
  summary({ id: canecaId, name: 'Caneca branca', sourcingMode: 'stock', mainSupplierName: 'Couros Paulista' }),
  summary({ id: id(1204), name: 'Banco de couro', sourcingMode: 'to_order' }),
]

/** camisetaDetail splits its stock by Tamanho; Gravação is an option that does not. */
export const camisetaDetail: Item = catalogItem({
  id: camisetaId,
  name: 'Camiseta',
  sourcingMode: 'stock',
  options: [
    {
      id: tamanhoId,
      name: 'Tamanho',
      required: true,
      splitsStock: true,
      choices: [
        { id: sizeChoices.P, label: 'P', extraPrice: { cents: 0, currency: 'BRL' }, extraDays: 0 },
        { id: sizeChoices.M, label: 'M', extraPrice: { cents: 0, currency: 'BRL' }, extraDays: 0 },
        { id: sizeChoices.G, label: 'G', extraPrice: { cents: 0, currency: 'BRL' }, extraDays: 0 },
      ],
    },
    {
      id: gravacaoId,
      name: 'Gravação',
      required: false,
      splitsStock: false,
      choices: [{ id: id(1304), label: 'Nome', extraPrice: { cents: 1500, currency: 'BRL' }, extraDays: 1 }],
    },
  ],
})

export const canecaDetail: Item = catalogItem({ id: canecaId, name: 'Caneca branca', sourcingMode: 'stock' })

/** Everything a test can look at after the screen called the API. */
export interface Seen {
  lists: URLSearchParams[]
  entries: { body: StockEntryRequest; key: string | null }[]
  adjustments: { id: string; body: Record<string, unknown> }[]
  minimums: { id: string; body: Record<string, unknown> }[]
  counts: { body: StockCountRequest; key: string | null }[]
  restocks: { body: Record<string, unknown>; key: string | null }[]
  movementPages: { id: string; cursor: string | null }[]
  catalogQueries: (string | null)[]
}

/** Backend says what the handlers serve; `stock` is changed in place by the writes. */
export interface Backend {
  stock?: StockItem[]
  review?: StockReview[]
  stockEnabled?: boolean
  mainSupplier?: boolean
  catalog?: ItemSummary[]
}

/** serve answers the reads and writes of Estoque from a small stock kept in memory. */
export function serve(backend: Backend = {}) {
  const stock = backend.stock ?? [camisetaM, camisetaG, caneca].map((item) => ({ ...item }))
  const seen: Seen = { lists: [], entries: [], adjustments: [], minimums: [], counts: [], restocks: [], movementPages: [], catalogQueries: [] }
  const detail = (item: Item): Item => (backend.mainSupplier === false ? { ...item, mainSupplier: null } : item)

  const handlers = [
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings({ stockEnabled: backend.stockEnabled ?? true }))),
    http.get('*/api/v1/admin/inventory/stock', ({ request }) => {
      const params = new URL(request.url).searchParams
      seen.lists.push(params)
      const q = params.get('q')?.toLowerCase()
      const items = stock.filter((item) => (q === undefined || item.name.toLowerCase().includes(q)) && (params.get('low') !== 'true' || item.low))
      return HttpResponse.json({ items, review: backend.review ?? [] })
    }),
    http.get('*/api/v1/admin/inventory/stock/:stockItemId/movements', ({ request, params }) => {
      const cursor = new URL(request.url).searchParams.get('cursor')
      seen.movementPages.push({ id: String(params.stockItemId), cursor })
      return cursor === null ? HttpResponse.json({ items: movements.slice(0, 3), nextCursor: 'page-2' }) : HttpResponse.json({ items: movements.slice(3) })
    }),
    http.post('*/api/v1/admin/inventory/entries', async ({ request }) => {
      const body = (await request.json()) as StockEntryRequest
      seen.entries.push({ body, key: request.headers.get('Idempotency-Key') })
      const target = stock.find((item) => item.catalogItemId === body.catalogItemId && item.choices.every((choice) => body.choiceIds.includes(choice.choiceId)))
      if (target === undefined) return HttpResponse.json(stockItem({ id: id(2999), name: 'Novo', catalogItemId: body.catalogItemId, onHand: body.quantity, available: body.quantity, reserved: 0 }), { status: 201 })
      target.onHand += body.quantity
      target.available += body.quantity
      target.version += 1
      return HttpResponse.json(target, { status: 201 })
    }),
    http.post('*/api/v1/admin/inventory/stock/:stockItemId/adjustments', async ({ request, params }) => {
      const body = (await request.json()) as { onHand: number }
      seen.adjustments.push({ id: String(params.stockItemId), body: body as unknown as Record<string, unknown> })
      const target = stock.find((item) => item.id === params.stockItemId)
      if (target === undefined) return problem(404, 'not_found', 'Não achei')
      target.onHand = body.onHand
      target.available = body.onHand - target.reserved
      target.version += 1
      return HttpResponse.json(target)
    }),
    http.put('*/api/v1/admin/inventory/stock/:stockItemId/minimum', async ({ request, params }) => {
      const body = (await request.json()) as { minQuantity: number | null }
      seen.minimums.push({ id: String(params.stockItemId), body: body as unknown as Record<string, unknown> })
      const target = stock.find((item) => item.id === params.stockItemId)
      if (target === undefined) return problem(404, 'not_found', 'Não achei')
      target.minQuantity = body.minQuantity
      target.low = body.minQuantity !== null && target.available < body.minQuantity
      target.version += 1
      return HttpResponse.json(target)
    }),
    http.post('*/api/v1/admin/inventory/counts', async ({ request }) => {
      const body = (await request.json()) as StockCountRequest
      seen.counts.push({ body, key: request.headers.get('Idempotency-Key') })
      const adjusted: StockItem[] = []
      for (const line of body.lines) {
        const target = stock.find((item) => item.id === line.stockItemId)
        if (target === undefined || target.onHand === line.counted) continue
        target.onHand = line.counted
        target.available = line.counted - target.reserved
        target.version += 1
        adjusted.push(target)
      }
      return HttpResponse.json({ adjusted })
    }),
    http.get('*/api/v1/admin/catalog/items', ({ request }) => {
      const q = new URL(request.url).searchParams.get('q')
      seen.catalogQueries.push(q)
      const items = (backend.catalog ?? catalogSummaries).filter((item) => q === null || item.name.toLowerCase().includes(q.toLowerCase()))
      return HttpResponse.json({ items })
    }),
    http.get(`*/api/v1/admin/catalog/items/${camisetaId}`, () => HttpResponse.json(detail(camisetaDetail))),
    http.get(`*/api/v1/admin/catalog/items/${canecaId}`, () => HttpResponse.json(detail(canecaDetail))),
    http.post('*/api/v1/admin/purchasing/restock-lines', async ({ request }) => {
      const body = (await request.json()) as { stockItemId: string; quantity: number }
      seen.restocks.push({ body, key: request.headers.get('Idempotency-Key') })
      const target = stock.find((item) => item.id === body.stockItemId)
      return HttpResponse.json(
        {
          lineId: id(4001),
          stockItemId: body.stockItemId,
          catalogItemId: target?.catalogItemId ?? canecaId,
          name: target?.name ?? 'Caneca branca',
          quantity: body.quantity,
          choices: [],
          supplierId: id(7001),
          supplierName: 'Couros Paulista',
          published: false,
          version: 1,
        },
        { status: 201 },
      )
    }),
  ]
  return { handlers, seen, stock }
}
