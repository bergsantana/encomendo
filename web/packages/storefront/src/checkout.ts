import type { StoreCheckoutDue, StoreQuote } from '@encomendo/api'

import { formatMoney, type MoneyValue } from './format'

/**
 * missingToMinimum is what the cart lacks to reach the store page's minimum
 * order (ADR 0046): the minimum less the lines as priced, the frete left out.
 * It is null when the quote says nothing is lacking. The server's own
 * `missingToMinimum` is used when it sends one; only without it does this take
 * whole cents away from the server's numbers (a server that predates the
 * field). It prices nothing.
 */
export function missingToMinimum(quote: StoreQuote): MoneyValue | null {
  if (quote.belowMinimum !== true || quote.minimum === undefined) return null
  if (quote.missingToMinimum !== undefined) return quote.missingToMinimum
  const items = quote.lines.reduce((sum, line) => sum + line.price.cents, 0)
  return { cents: Math.max(quote.minimum.cents - items, 0), currency: quote.minimum.currency }
}

/**
 * minimumWords is the sentence a cart below the minimum shows, "O pedido
 * mínimo é R$ 5,00. Faltam R$ 2,00.", or null while the cart reaches it.
 */
export function minimumWords(quote: StoreQuote | null): string | null {
  if (quote === null || quote.belowMinimum !== true || quote.minimum === undefined) return null
  const missing = missingToMinimum(quote)
  return `O pedido mínimo é ${formatMoney(quote.minimum)}.${missing === null ? '' : ` Faltam ${formatMoney(missing)}.`}`
}

/**
 * checkoutKindWords names what "Pagar agora" is: "Sinal (50%)", "Sinal
 * mínimo" (the sinal was raised to the online minimum) or "Pedido todo, com o
 * frete". The server's `wholeOrder` says the ask is the whole order even with
 * a sinal due (ADR 0048 choice D: what would be left is under R$ 5,00), and
 * its `raised` that the sinal was raised; without either the page reads an
 * amount above the quote's sinal as raised.
 */
export function checkoutKindWords(quote: StoreQuote, due: StoreCheckoutDue): string {
  if (due.kind !== 'deposit' || due.wholeOrder === true) return 'Pedido todo, com o frete'
  const raised = due.raised ?? due.amount.cents > quote.deposit.cents
  return raised ? 'Sinal mínimo' : `Sinal (${quote.depositPercent}%)`
}

/**
 * checkoutThing is what a checkout asks, in the sentence "pague {o sinal | o
 * pedido}": the order when the ask is the whole order (`wholeOrder`, ADR
 * 0048 choice D), whatever its kind.
 */
export function checkoutThing(kind: 'deposit' | 'balance', wholeOrder = false): string {
  return kind === 'deposit' && !wholeOrder ? 'o sinal' : 'o pedido'
}

/** checkoutLabel is what a checkout asks as a caption, "Sinal" or "Total do pedido" (the latter whenever the term's `wholeOrder` says it asks the whole order). */
export function checkoutLabel(kind: 'deposit' | 'balance', wholeOrder = false): string {
  return kind === 'deposit' && !wholeOrder ? 'Sinal' : 'Total do pedido'
}
