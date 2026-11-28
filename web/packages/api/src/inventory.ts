import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import { type PageRequest, queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** StockItem is an item de estoque: a catalog item plus one choice for each option that splits its stock, with what is on hand, reserved and available. */
export type StockItem = Schemas['StockItem']
/** StockChoice is one choice that splits an item's stock ("Tamanho: M"). */
export type StockChoice = Schemas['StockChoice']
/** StockList is "Itens": the items de estoque, and `review`, the ones "Revise o estoque" lists. */
export type StockList = Schemas['StockList']
/** StockReview is one item de estoque that needs a look, with why. */
export type StockReview = Schemas['StockReview']
/** StockMovement is one line of "Movimentos"; movements are append-only. */
export type StockMovement = Schemas['StockMovement']
/** StockMovementPage is one page of "Movimentos", newest first. */
export type StockMovementPage = Schemas['StockMovementPage']
/** MovementKind is what a movement was: an entry, a receipt, an adjustment, a consumption or a write-off. */
export type MovementKind = Schemas['MovementKind']
/** AdjustReason is the "Motivo" of an adjustment: Contagem, Perda, Avaria or Correção. */
export type AdjustReason = Schemas['AdjustReason']
/** StockEntryRequest is the body of "Registrar entrada". */
export type StockEntryRequest = Schemas['StockEntryRequest']
/** StockAdjustmentRequest is the body of "Salvar ajuste": the new quantity on hand, the reason and the version read. */
export type StockAdjustmentRequest = Schemas['StockAdjustmentRequest']
/** StockMinimumRequest is the body of "Estoque mínimo": the minimum (null removes the warning) and the version read. */
export type StockMinimumRequest = Schemas['StockMinimumRequest']
/** StockCountRequest is the body of "Salvar contagem": one counted quantity per item, each with the version it was read at. */
export type StockCountRequest = Schemas['StockCountRequest']
/** StockCountResult is the items de estoque a count adjusted. */
export type StockCountResult = Schemas['StockCountResult']
/** InventoryToday is Hoje's "Estoque baixo" entries. */
export type InventoryToday = Schemas['InventoryToday']

/** StockListRequest narrows "Itens": `q` is the search by item name, `low` keeps only the items below their minimum ("Estoque baixo"). */
export interface StockListRequest {
  q?: string
  low?: boolean
}

// Every role reads the stock (`order:read`); only `inventory:adjust` (owner,
// admin) writes. Estoque off answers `stock_disabled` to all of it, except
// `inventoryToday`, which then has no entries.

const inventory = '/api/v1/admin/inventory'

function stockPath(stockItemId: string, rest = ''): string {
  return `${inventory}/stock/${encodeURIComponent(stockItemId)}${rest}`
}

/**
 * listStock calls GET /api/v1/admin/inventory/stock: every item de estoque
 * with its quantities, by item name, plus `review`, the items whose catalog
 * item changed under them. Estoque off throws `stock_disabled`.
 */
export function listStock(client: HttpClient, request: StockListRequest = {}): Promise<StockList> {
  return client.get<StockList>(`${inventory}/stock${queryString({ q: request.q, low: request.low })}`)
}

/** listStockMovements calls GET …/stock/{stockItemId}/movements: "Movimentos", newest first; an unknown id throws `not_found`. */
export function listStockMovements(client: HttpClient, stockItemId: string, request: PageRequest = {}): Promise<StockMovementPage> {
  return client.get<StockMovementPage>(stockPath(stockItemId, `/movements${queryString({ cursor: request.cursor, limit: request.limit })}`))
}

/**
 * recordStockEntry calls POST …/entries ("Registrar entrada"). The item de
 * estoque is made on its first entry. `idempotencyKey` is made once per tap
 * (`newIdempotencyKey`) and sent again, unchanged, on a retry, which then
 * answers the same item instead of adding the quantity twice.
 */
export function recordStockEntry(client: HttpClient, body: StockEntryRequest, idempotencyKey: string): Promise<StockItem> {
  return client.post<StockItem>(`${inventory}/entries`, body, { headers: idempotencyHeaders(idempotencyKey) })
}

/**
 * adjustStock calls POST …/stock/{stockItemId}/adjustments ("Salvar ajuste").
 * A quantity below what is reserved, or the same as now, throws `invalid` on
 * `onHand`; someone saving first throws `version_conflict`.
 */
export function adjustStock(client: HttpClient, stockItemId: string, body: StockAdjustmentRequest): Promise<StockItem> {
  return client.post<StockItem>(stockPath(stockItemId, '/adjustments'), body)
}

/** setStockMinimum calls PUT …/stock/{stockItemId}/minimum ("Estoque mínimo"); a `null` minimum removes the warning. */
export function setStockMinimum(client: HttpClient, stockItemId: string, body: StockMinimumRequest): Promise<StockItem> {
  return client.put<StockItem>(stockPath(stockItemId, '/minimum'), body)
}

/**
 * recordStockCount calls POST …/counts ("Salvar contagem"). Every line sends
 * the `version` it was read at; all or nothing: an item that moved since
 * throws `stock_moved` with `references` naming those items, and nothing is
 * saved. `idempotencyKey` is made once per tap and kept across retries.
 */
export function recordStockCount(client: HttpClient, body: StockCountRequest, idempotencyKey: string): Promise<StockCountResult> {
  return client.post<StockCountResult>(`${inventory}/counts`, body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** inventoryToday calls GET …/today: Hoje's "Estoque baixo" entries, for `inventory:adjust` only; with Estoque off it has none. */
export function inventoryToday(client: HttpClient): Promise<InventoryToday> {
  return client.get<InventoryToday>(`${inventory}/today`)
}
