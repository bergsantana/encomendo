import type { StoreWords } from '@encomendo/api'

/** MoneyValue is an amount as the API sends it: integer cents and a currency. */
export interface MoneyValue {
  cents: number
  currency: string
}

/** formatMoney shows integer cents as currency, such as "R$ 1.234,56". It never does arithmetic on the amount. */
export function formatMoney(money: MoneyValue): string {
  return new Intl.NumberFormat('pt-BR', { style: 'currency', currency: money.currency }).format(money.cents / 100)
}

/**
 * formatSignedDifference shows a price difference from the sheet of a swap:
 * "+ R$ 120,00", "− R$ 40,00" (a real minus sign) or "Mesmo preço". It takes
 * the two amounts the server computed and subtracts whole cents.
 */
export function formatSignedDifference(from: MoneyValue, to: MoneyValue): string {
  const difference = to.cents - from.cents
  if (difference === 0) return 'Mesmo preço'
  const amount = formatMoney({ cents: Math.abs(difference), currency: to.currency })
  return `${difference > 0 ? '+' : '−'} ${amount}`
}

/**
 * formatWeekdayDate shows a calendar day from the API ("2026-12-12") as
 * "sáb., 12/12/2026". A civil day has no time zone, so the viewer's zone never
 * moves it (docs/product/design-document.md, Milestone 4 screens).
 */
export function formatWeekdayDate(day: string): string {
  return new Intl.DateTimeFormat('pt-BR', { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(`${day}T12:00:00Z`),
  )
}

/** formatDays shows a number of days: "1 dia", "3 dias". */
export function formatDays(days: number): string {
  return days === 1 ? '1 dia' : `${days} dias`
}

/** countWords shows a count with the store's word for its items: "1 peça", "3 peças" (or "item", "itens"). */
export function countWords(count: number, words: StoreWords): string {
  return `${count} ${count === 1 ? words.item : words.items.toLocaleLowerCase('pt-BR')}`
}

/**
 * safeUrl returns the URL when it is safe to put in an `href` or an `src`:
 * a path on the same host, or http(s). It returns undefined for anything
 * else, a `javascript:` or `data:` URL included, so a value that went wrong
 * on the server can never run a script on a store host.
 */
export function safeUrl(url: string | undefined): string | undefined {
  if (url === undefined) return undefined
  if (url.startsWith('/') && !url.startsWith('//')) return url
  return /^https?:\/\//i.test(url) ? url : undefined
}

/** initials are the first letters of a store's first two words, for a store with no logo. */
export function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter((word) => word !== '')
    .slice(0, 2)
    .map((word) => word.charAt(0).toLocaleUpperCase('pt-BR'))
    .join('')
}
