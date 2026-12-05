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
 * formatInstantDate shows the day of an instant from the API ("2026-12-05T15:00:00Z")
 * as "sáb., 05/12/2026", in the viewer's zone: "Vale até {data}." is a moment
 * the client lives, unlike a civil day. A value that is no date shows nothing.
 */
export function formatInstantDate(instant: string): string {
  const moment = new Date(instant)
  if (Number.isNaN(moment.getTime())) return ''
  return new Intl.DateTimeFormat('pt-BR', { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric' }).format(moment)
}

/** formatInstantTime shows the time of an instant as "14:35", in the viewer's zone ("Este código vale até {hora}."). */
export function formatInstantTime(instant: string): string {
  const moment = new Date(instant)
  if (Number.isNaN(moment.getTime())) return ''
  return new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit' }).format(moment)
}

/**
 * formatDeadline shows when an order must be paid by, "sábado, 14:35": the
 * weekday and the hour of an instant in the viewer's zone. The deadline is
 * at most a day away, so the weekday names it without a date ("Pague até
 * {dia da semana}, {hora}", ADR 0046). A value that is no date shows nothing.
 */
export function formatDeadline(instant: string): string {
  const moment = new Date(instant)
  if (Number.isNaN(moment.getTime())) return ''
  const weekday = new Intl.DateTimeFormat('pt-BR', { weekday: 'long' }).format(moment)
  const time = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit' }).format(moment)
  return `${weekday}, ${time}`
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
 *
 * One exception, for local development: when the page itself is served over
 * `http:`, an absolute `http:` URL is accepted too, because the dev object
 * store signs photo URLs as `http://localhost:9000/...`. A page served over
 * `https:` (production) never accepts `http:`, so no mixed content. Only
 * photo URLs pass through here for that purpose; `safeWhatsappUrl` and
 * `safeExternalUrl` check `https:` again on their own.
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
    const protocol = new URL(url).protocol
    return protocol === 'https:' || (protocol === 'http:' && pageIsServedOverHttp()) ? url : undefined
  } catch {
    return undefined
  }
}

/** pageIsServedOverHttp is true only in a browser page loaded over plain `http:`, which is local development. */
function pageIsServedOverHttp(): boolean {
  return typeof window !== 'undefined' && window.location.protocol === 'http:'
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

/**
 * safeExternalUrl returns an owner's external link (a strip item, a social
 * network) as the parsed `https` address, or undefined: no relative path, no
 * user or password, a host with a dot. The `href` is built from the parsed URL
 * and never from the raw text, so nothing but an address can reach it (ADR 0037).
 */
export function safeExternalUrl(url: string | undefined): string | undefined {
  if (url === undefined || url.startsWith('/') || safeUrl(url) === undefined) return undefined
  try {
    const parsed = new URL(url)
    if (parsed.protocol !== 'https:' || parsed.username !== '' || parsed.password !== '' || !parsed.hostname.includes('.')) return undefined
    return parsed.href
  } catch {
    return undefined
  }
}

/** maxMailboxLength is the longest footer address the server accepts (`maxFooterEmail`). */
const maxMailboxLength = 120

/** mailtoSpecial are the characters that start or join a mailto parameter, or escape one. */
const mailtoSpecial = '?&%/#,;<>"\\'

function hasControlOrSpace(text: string): boolean {
  return (
    /\s/.test(text) ||
    [...text].some((char) => {
      const code = char.charCodeAt(0)
      return code < 0x20 || (code >= 0x7f && code <= 0x9f) || code === 0xfeff
    })
  )
}

/**
 * safeMailbox returns the address to put in a `mailto:` link, or undefined
 * when it is not safe to. It refuses the same characters as `checkEmail` in
 * `backend/internal/domain/portal/footer.go` (`mailtoSpecial`: ? & % / # , ; < > " \,
 * plus white space and control characters), so an address can never start or
 * join a mailto parameter and add a bcc, a subject or a body to the client's
 * message. A shape check only: one `@`, a local part and a domain with a dot.
 */
export function safeMailbox(value: string | undefined): string | undefined {
  const text = (value ?? '').trim()
  if (text === '' || text.length > maxMailboxLength) return undefined
  if (hasControlOrSpace(text) || [...mailtoSpecial].some((char) => text.includes(char))) return undefined
  const parts = text.split('@')
  const [local, domain] = parts
  if (parts.length !== 2 || local === '' || domain === undefined || !domain.replace(/^\.+|\.+$/g, '').includes('.')) return undefined
  return text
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
