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

// Backslashes and ASCII control characters: browsers drop tabs and newlines
// and read "\" as "/", so "/\evil.example" and "/\t/evil.example" name another host.
// eslint-disable-next-line no-control-regex -- the control characters are the point
const unsafeCharacters = /[\u0000-\u001f\u007f\\]/

const placeholderOrigin = 'https://x.invalid'

/**
 * safeUrl returns the URL when it is safe to put in an `href` or an `src`:
 * a path that stays on the same host, or an absolute `https:` URL. It returns
 * undefined for anything else, a `javascript:` or `data:` URL, plain `http:`
 * and a path that resolves to another host included, so a value that went
 * wrong on the server can never run a script or leave the store host.
 * A path is checked by resolving it against a placeholder origin and requiring
 * the origin to stay unchanged.
 */
export function safeUrl(url: string | undefined): string | undefined {
  if (url === undefined || url === '' || unsafeCharacters.test(url)) return undefined
  if (url.startsWith('/')) {
    try {
      return new URL(url, placeholderOrigin).origin === placeholderOrigin ? url : undefined
    } catch {
      return undefined
    }
  }
  try {
    return new URL(url).protocol === 'https:' ? url : undefined
  } catch {
    return undefined
  }
}

/**
 * safeWhatsappUrl returns the URL only when it is an `https://wa.me/...` link
 * with no credentials or port. WhatsApp is always a `wa.me` link the API
 * returns (docs/architecture.md section 2, rule 8); any other host is refused.
 */
export function safeWhatsappUrl(url: string | undefined): string | undefined {
  const safe = safeUrl(url)
  if (safe === undefined || url === undefined) return undefined
  try {
    const parsed = new URL(url)
    const plain = parsed.hostname === 'wa.me' && parsed.username === '' && parsed.password === '' && parsed.port === ''
    return parsed.protocol === 'https:' && plain ? url : undefined
  } catch {
    return undefined
  }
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
