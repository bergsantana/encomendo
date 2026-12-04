import { expect, type Page } from '@playwright/test'

import type { Api, PlacedOrder } from './support'

// Helpers the milestone 6 real-stack flows share (estoque.spec.ts,
// producao.spec.ts, pedido-misto.spec.ts and phone-estoque-producao.spec.ts):
// they seed what Estoque and Produção need through the API, where the UI path
// is long and covered by another spec, and they read the store's own answers.

/** Choice is one choice of a customization option, as the API answers it. */
export interface Choice {
  id: string
  label: string
}

/** CatalogItem is the part of a saved catalog item the flows read. */
export interface CatalogItem {
  id: string
  name: string
  options: { id: string; name: string; choices: Choice[] }[]
}

interface Settings {
  version: number
  [field: string]: unknown
}

/**
 * updateSettings turns `change` into the store's settings through the API,
 * keeping every other field, with the version just read. The settings screen
 * has its own UI flows; the other flows only need Estoque or Produção on.
 */
export async function updateSettings(api: Api, change: Record<string, unknown>): Promise<void> {
  const current = await api.send<Settings>('GET', '/api/v1/admin/settings')
  const kept = ['stockEnabled', 'productionEnabled', 'purchaseBeforeDeposit', 'depositPercent', 'assemblyDays', 'safetyMarginDays', 'whatsappPhone', 'timeZone', 'weeklyCapacity']
  const body: Record<string, unknown> = { version: current.version }
  for (const field of kept) if (current[field] !== undefined) body[field] = current[field]
  await api.send('PUT', '/api/v1/admin/settings', { ...body, ...change })
}

/** seedSupplier makes a supplier and returns its id. */
export async function seedSupplier(api: Api, name: string): Promise<string> {
  return (await api.send<{ id: string }>('POST', '/api/v1/admin/suppliers', { name, whatsappPhone: '5511987654321' })).id
}

/** ItemSpec is what a seeded catalog item is called, costs and offers; how it is obtained is the seed function's. */
export interface ItemSpec {
  name: string
  priceCents: number
  /** options are the item's customization options; `splitsStock` marks "Separa o estoque". */
  options?: { name: string; splitsStock: boolean; choices: string[] }[]
}

function optionInputs(options: ItemSpec['options']): unknown[] {
  return (options ?? []).map((option) => ({
    name: option.name,
    required: option.splitsStock,
    splitsStock: option.splitsStock,
    choices: option.choices.map((label) => ({ label, extraPriceCents: 0, extraDays: 0 })),
  }))
}

/** seedToOrderItem makes a made-to-order item from `supplierId`, `leadDays` away. */
export async function seedToOrderItem(api: Api, supplierId: string, spec: ItemSpec, leadDays: number): Promise<CatalogItem> {
  return api.send<CatalogItem>('POST', '/api/v1/admin/catalog/items', {
    name: spec.name,
    description: '',
    categoryId: null,
    sourcingMode: 'to_order',
    priceCents: spec.priceCents,
    mainSupplier: { supplierId, leadDays, costCents: Math.round(spec.priceCents / 2) },
    attributeValueIds: [],
    options: optionInputs(spec.options),
    published: true,
  })
}

/** seedStockItem makes an item of origin Estoque, bought from `supplierId` when it is restocked. Estoque must be on. */
export async function seedStockItem(api: Api, supplierId: string, spec: ItemSpec): Promise<CatalogItem> {
  return api.send<CatalogItem>('POST', '/api/v1/admin/catalog/items', {
    name: spec.name,
    description: '',
    categoryId: null,
    sourcingMode: 'stock',
    priceCents: spec.priceCents,
    mainSupplier: { supplierId, leadDays: 7, costCents: Math.round(spec.priceCents / 2) },
    attributeValueIds: [],
    options: optionInputs(spec.options),
    published: true,
  })
}

/** seedInHouseItem makes an item of origin Produção própria that takes `productionDays` to make. Produção must be on. */
export async function seedInHouseItem(api: Api, spec: ItemSpec, productionDays: number): Promise<CatalogItem> {
  return api.send<CatalogItem>('POST', '/api/v1/admin/catalog/items', {
    name: spec.name,
    description: '',
    categoryId: null,
    sourcingMode: 'in_house',
    priceCents: spec.priceCents,
    productionDays,
    productionCostCents: Math.round(spec.priceCents / 3),
    mainSupplier: null,
    backupSupplier: null,
    attributeValueIds: [],
    options: optionInputs(spec.options),
    published: true,
  })
}

/** enterStock puts `quantity` units on the shelf, one choice for each option that splits the stock. */
export async function enterStock(api: Api, item: CatalogItem, choiceIds: string[], quantity: number, key: string): Promise<void> {
  await api.send('POST', '/api/v1/admin/inventory/entries', { catalogItemId: item.id, choiceIds, quantity, note: '' }, { 'idempotency-key': key })
}

/** OrderLine is one loose item of a seeded order. */
export interface OrderLine {
  itemId: string
  quantity: number
  /** options are the choices of the item's options, by id. */
  options?: { optionId: string; choiceId: string }[]
}

/** PlacedOrderView is what the API answers for the order a flow just made. */
export interface PlacedOrderView extends PlacedOrder {
  /** deliveryDate is "Entrega prevista", the API's civil date (YYYY-MM-DD). */
  deliveryDate: string
}

/**
 * placeOrderOf sells `lines` to a new customer through the API and, with
 * `deposit`, records the deposit by hand, which releases the order. The order
 * screen and Novo pedido have their own UI flows (pedidos.spec.ts).
 */
export async function placeOrderOf(api: Api, lines: OrderLine[], key: string, deposit: boolean): Promise<PlacedOrderView> {
  const created = await api.send<{ order: { id: string; number: string; version: number; deliveryDate: string; depositOwed: { cents: number } } }>(
    'POST',
    '/api/v1/admin/orders',
    { newCustomer: { name: 'Rafael Lima', phone: '5592991234567', document: { kind: 'cpf', value: '52998224725' } }, lines, terms: { handover: 'pickup', freightCents: 0 } },
    { 'idempotency-key': `${key}-order` },
  )
  const { order } = created
  if (deposit) {
    await api.send('POST', `/api/v1/admin/orders/${order.id}/payments`, { kind: 'deposit', amountCents: order.depositOwed.cents, method: 'pix', version: order.version }, { 'idempotency-key': `${key}-deposit` })
  }
  return { id: order.id, number: order.number, deliveryDate: order.deliveryDate }
}

/** brDate writes an API civil date (YYYY-MM-DD) as the screens do, DD/MM/YYYY. */
export function brDate(civil: string): string {
  const [year, month, day] = civil.split('-')
  return `${day}/${month}/${year}`
}

/** menuLink is an entry of the main menu at desktop width. */
export function menuLink(page: Page, name: string): ReturnType<Page['getByRole']> {
  return page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name, exact: true })
}

/** expectFontAtLeast checks the text of every element in `texts` is at least `min` px. */
export async function expectFontAtLeast(min: number, ...texts: ReturnType<Page['getByText']>[]): Promise<void> {
  for (const text of texts) {
    const size = await text.evaluate((node) => Number.parseFloat(getComputedStyle(node).fontSize))
    expect(size, 'text size in px').toBeGreaterThanOrEqual(min)
  }
}
