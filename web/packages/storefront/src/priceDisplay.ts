import type { CatalogDisplay, StoreItem } from '@encomendo/api'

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
  /** cardInstallments is the server's "Parcelamento no cartão" for this price (ADR 0039); absent when the store takes no card payment or the price does not split. */
  cardInstallments?: StoreItem['cardInstallments']
}

/**
 * PriceState is the four states a product's price can be in on the page, kept
 * apart on purpose (ADR 0037): the owner's flag ("sob consulta"), the owner
 * hiding prices ("oculto"), and a product with no price and no flag, which the
 * schema does not allow ("indisponível").
 */
export type PriceState = 'price' | 'on_request' | 'hidden' | 'unavailable'

/**
 * PriceLine is one price the card shows: the price ("à vista / Pix") or the
 * card installments the server offered. An installment line has the value of
 * an installment only when the store pays the interest ("ou 3x de R$ 100,00
 * sem juros"); otherwise it has the count only ("ou até 12x no cartão"),
 * because what the client pays depends on rates the page never shows.
 */
export type PriceLine = { kind: 'cash'; money: MoneyValue } | { kind: 'installments'; count: number; installment?: MoneyValue }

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
 * de preços". The installment line is the server's `cardInstallments`, shown
 * only when "Mostrar parcelas" is on and the product has one; it is never
 * worked out here. The 'installments' priority puts it first and, when the
 * product has none, falls back to the price. "Mostrar total parcelado" shows a
 * total only when the server sends one, which it does not today, so it adds
 * nothing. A product on request never shows a price (and so never "R$ 0,00");
 * a product with no price and no flag is "unavailable" and cannot be bought.
 * Hiding the price (`showCash` off) leaves the product for sale. The cart, the
 * order summary and checkout do not read this: they always show every value.
 */
export function priceLines(product: PricedProduct, display: CatalogDisplay = defaultCatalogDisplay): PriceView {
  if (product.priceOnRequest === true) return { state: 'on_request', lines: [], inquiryUrl: safeWhatsappUrl(product.inquiryUrl), canBuy: false }
  const price = product.price
  if (!hasPrice(price)) return { state: 'unavailable', lines: [], canBuy: false }
  const offer = product.cardInstallments
  const cash: PriceLine[] = display.showCash ? [{ kind: 'cash', money: price }] : []
  const card: PriceLine[] = display.showInstallments && offer !== undefined && offer.count > 1 ? [installmentLine(offer)] : []
  const lines = display.priority === 'installments' ? [...card, ...cash] : [...cash, ...card]
  return { state: lines.length > 0 ? 'price' : 'hidden', lines, canBuy: true }
}

function installmentLine(offer: NonNullable<StoreItem['cardInstallments']>): PriceLine {
  if (offer.noInterest && offer.installment !== undefined) return { kind: 'installments', count: offer.count, installment: offer.installment }
  return { kind: 'installments', count: offer.count }
}
