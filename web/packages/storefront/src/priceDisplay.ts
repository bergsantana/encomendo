import type { CatalogDisplay } from '@encomendo/api'

import { safeWhatsappUrl, type MoneyValue } from './format'

/**
 * defaultCatalogDisplay is "Exibição de preços" when the owner never set it
 * (ADR 0037): the price first, every condition on.
 */
export const defaultCatalogDisplay: CatalogDisplay = { priority: 'cash', showCash: true, showInstallments: true, showInstallmentTotal: true }

/** PricedProduct is what the price display reads of an item or a kit. */
export interface PricedProduct {
  /** price is absent when the product is on request. */
  price?: MoneyValue
  priceOnRequest?: boolean
  inquiryUrl?: string
}

/**
 * PriceState is the four states a product's price can be in on the page, kept
 * apart on purpose (ADR 0037): the owner's flag ("sob consulta"), the owner
 * hiding prices ("oculto"), and a product with no price and no flag, which the
 * schema does not allow ("indisponível").
 */
export type PriceState = 'price' | 'on_request' | 'hidden' | 'unavailable'

/** PriceLine is one price the card shows. Only the price ("à vista / Pix") exists today; an installment line is a new `kind`. */
export interface PriceLine {
  kind: 'cash'
  money: MoneyValue
}

/** PriceView is what a card or the kit page shows of one product's price. */
export interface PriceView {
  state: PriceState
  /** lines are the prices to show, the owner's priority first; empty unless `state` is 'price'. */
  lines: PriceLine[]
  /** inquiryUrl is the `wa.me` link of "Consultar produto", only for an on-request product the store can be asked about. */
  inquiryUrl?: string
  /** canBuy says the product may have an "Adicionar" button: it has a price to buy at, shown or not. */
  canBuy: boolean
}

function hasPrice(price: MoneyValue | undefined): price is MoneyValue {
  return price !== undefined && price.cents > 0
}

/**
 * priceLines decides what a product's price shows under the owner's "Exibição
 * de preços". Encomendo has no installment rule, so an installment condition is
 * never available: the 'installments' priority falls back to the price, and a
 * future installment field only adds a case here. A product on request never
 * shows a price (and so never "R$ 0,00"); a product with no price and no flag
 * is "unavailable" and cannot be bought. Hiding the price (`showCash` off)
 * leaves the product for sale. The cart, the order summary and checkout do not
 * read this: they always show every value.
 */
export function priceLines(product: PricedProduct, display: CatalogDisplay = defaultCatalogDisplay): PriceView {
  if (product.priceOnRequest === true) return { state: 'on_request', lines: [], inquiryUrl: safeWhatsappUrl(product.inquiryUrl), canBuy: false }
  const price = product.price
  if (!hasPrice(price)) return { state: 'unavailable', lines: [], canBuy: false }
  const order: readonly ('cash' | 'installments')[] = display.priority === 'installments' ? ['installments', 'cash'] : ['cash', 'installments']
  const lines = order.flatMap((kind): PriceLine[] => (kind === 'cash' && display.showCash ? [{ kind: 'cash', money: price }] : []))
  return { state: lines.length > 0 ? 'price' : 'hidden', lines, canBuy: true }
}
