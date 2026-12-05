/**
 * formatDate shows an instant from the API as a pt-BR date, such as
 * "02/12/2026", in the viewer's time zone unless one is given. Dates are
 * only displayed here; the backend calculates them.
 */
export function formatDate(iso: string, timeZone?: string): string {
  return new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric', timeZone }).format(new Date(iso))
}

/**
 * formatDeadline shows when an unpaid order is cancelled by itself, "sábado,
 * 14:35": the weekday and the hour of an instant in the store's time zone
 * (viewer's when none is given). The deadline is a day away at most, so the
 * weekday names it (ADR 0046). It is only displayed here.
 */
export function formatDeadline(iso: string, timeZone?: string): string {
  const moment = new Date(iso)
  if (Number.isNaN(moment.getTime())) return ''
  const weekday = new Intl.DateTimeFormat('pt-BR', { weekday: 'long', timeZone }).format(moment)
  const time = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit', timeZone }).format(moment)
  return `${weekday}, ${time}`
}

/**
 * formatCivilDate shows a calendar day from the API ("2026-12-12", such as a
 * delivery date) as "12/12/2026". A civil day has no time zone, so it is
 * written as it came and never moved by the viewer's zone.
 */
export function formatCivilDate(day: string): string {
  return formatDate(`${day}T12:00:00Z`, 'UTC')
}

/**
 * formatLongDay shows a calendar day from the API as the title of Hoje does,
 * "sexta-feira, 27 de novembro". Like `formatCivilDate` it never moves the day
 * by the viewer's zone.
 */
export function formatLongDay(day: string): string {
  return new Intl.DateTimeFormat('pt-BR', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(`${day}T12:00:00Z`))
}

/**
 * formatMonth shows the month of a calendar day from the API as "dezembro de
 * 2026", for the rows of "Taxa do Encomendo › Ver por mês". Like
 * `formatCivilDate` it never moves the day by the viewer's zone.
 */
export function formatMonth(day: string): string {
  return new Intl.DateTimeFormat('pt-BR', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${day}T12:00:00Z`))
}

/** formatMoney shows integer cents as currency, such as "R$ 129,90". The amount is never turned into a float for arithmetic. */
export function formatMoney(cents: number, currency: string): string {
  return new Intl.NumberFormat('pt-BR', { style: 'currency', currency }).format(cents / 100)
}

/**
 * formatPrice shows a catalog price, or "Sob consulta" when the API sent none:
 * an item or kit with "Preço sob consulta" has no price (ADR 0037).
 */
export function formatPrice(price: { cents: number; currency: string } | undefined): string {
  return price === undefined ? 'Sob consulta' : formatMoney(price.cents, price.currency)
}

/** formatMargin shows a margin the server computed as "{valor} ({n}%)", from its cents and basis points. */
export function formatMargin(margin: { cents: number; basisPoints: number }, currency: string): string {
  const percent = new Intl.NumberFormat('pt-BR', { style: 'percent', maximumFractionDigits: 2 }).format(margin.basisPoints / 10_000)
  return `${formatMoney(margin.cents, currency)} (${percent})`
}

/** formatRate shows a rate the server sent in basis points with two decimals, as "2,49%" (249) and "2,00%" (200): a card's monthly anticipation rate. */
export function formatRate(basisPoints: number): string {
  return `${new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(basisPoints / 100)}%`
}

/** formatFeeRate shows the store's Taxa do Encomendo in basis points without a needless decimal: "1%" (100), "1,5%" (150), "2,49%" (249). */
export function formatFeeRate(basisPoints: number): string {
  return `${new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 0, maximumFractionDigits: 2 }).format(basisPoints / 100)}%`
}

/** formatDays shows a number of days: "1 dia", "3 dias". */
export function formatDays(days: number): string {
  return days === 1 ? '1 dia' : `${days} dias`
}

// Whole part with optional thousands dots, or plain digits; a comma or a dot, then one or two decimals.
const moneyText = /^(\d{1,3}(?:\.\d{3})+|\d+)(?:[,.](\d{1,2}))?$/

/**
 * parseCents reads what a person typed in a money field ("129,90", "1.234,5",
 * "R$ 50") as integer cents, or null when it is not an amount. It works on
 * the digits, never on floats, so no cent is lost.
 */
export function parseCents(text: string): number | null {
  const match = moneyText.exec(text.replace(/^R\$\s*/, '').trim())
  if (match === null) return null
  const whole = (match[1] ?? '').replaceAll('.', '')
  if (whole.length > 12) return null
  return Number(whole) * 100 + Number((match[2] ?? '').padEnd(2, '0'))
}

/** centsToText fills a money field with integer cents, as "129,90". */
export function centsToText(cents: number): string {
  return `${Math.trunc(cents / 100)},${String(cents % 100).padStart(2, '0')}`
}

/**
 * storeDay is the calendar day it is now in the store's time zone, as
 * "YYYY-MM-DD". The client may read its own clock for this in two places
 * only: to place "Hoje" on the order's timeline, and to choose the bounds of
 * Financeiro's presets. Deadlines, alerts and every date of an order are the
 * API's, never worked out from this. Anúncios also reads it for two display
 * facts that no field of the API carries: "Começa em {data}" on an active ad
 * whose start is still ahead, and the start "Novo anúncio" proposes (today).
 * The server checks that start again. A zone the browser does not know, or no
 * zone, falls back to the viewer's own.
 */
export function storeDay(timeZone?: string, now: Date = new Date()): string {
  const format = (zone: string | undefined) => new Intl.DateTimeFormat('en-CA', { timeZone: zone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(now)
  try {
    return format(timeZone)
  } catch (failure) {
    if (!(failure instanceof RangeError)) throw failure
    return format(undefined)
  }
}
