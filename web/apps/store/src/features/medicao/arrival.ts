import type { StoreMeasurementInput, StoreUtmInput } from '@encomendo/api'

/**
 * Arrival is where a visitor came from: Meta's click id and the `utm_*` of the
 * address the first page was opened on (ADR 0043, phase 4). `landedAt` is the
 * browser's clock when the page was opened with them. It is kept in memory
 * until the visitor says "Aceitar", and in `localStorage` only after it.
 */
export interface Arrival {
  fbclid?: string
  utm?: StoreUtmInput
  landedAt: string
}

/** arrivalDays is how long an arrival is worth keeping: Meta's 7-day click window and its 7-day limit on an event's time. */
export const arrivalDays = 7

const dayMs = 24 * 60 * 60 * 1000
const utmKeys = ['source', 'medium', 'campaign', 'content', 'term'] as const

/** isClickId says a value fits `StoreMeasurementInput.fbclid`: 1 to 500 of letters, digits, "-" and "_". */
function isClickId(value: unknown): value is string {
  return typeof value === 'string' && /^[A-Za-z0-9_-]{1,500}$/.test(value)
}

/** isUtmValue says a value fits `StoreUtmInput`: 1 to 100 characters. A value that does not is left out, never cut. */
function isUtmValue(value: unknown): value is string {
  return typeof value === 'string' && value.length >= 1 && value.length <= 100
}

/** validUtm keeps the `utm` values that fit the contract; none left is no `utm`. */
export function validUtm(source: unknown): StoreUtmInput | undefined {
  if (typeof source !== 'object' || source === null) return undefined
  const found: StoreUtmInput = {}
  for (const key of utmKeys) {
    const value = (source as Record<string, unknown>)[key]
    if (isUtmValue(value)) found[key] = value
  }
  return Object.keys(found).length === 0 ? undefined : found
}

/** arrivalFrom builds an arrival from parts, dropping what does not fit the contract; it is null when nothing is left. */
export function arrivalFrom(fbclid: unknown, utm: unknown, landedAt: Date): Arrival | null {
  const click = isClickId(fbclid) ? fbclid : undefined
  const campaign = validUtm(utm)
  if (click === undefined && campaign === undefined) return null
  return { ...(click === undefined ? {} : { fbclid: click }), ...(campaign === undefined ? {} : { utm: campaign }), landedAt: landedAt.toISOString() }
}

/** readArrival reads `fbclid` and `utm_*` from an address's query; null when it carries none that fit. */
export function readArrival(search: string, now: Date): Arrival | null {
  const query = new URLSearchParams(search)
  const utm: Record<string, string> = {}
  for (const key of utmKeys) {
    const value = query.get(`utm_${key}`)
    if (value !== null) utm[key] = value
  }
  return arrivalFrom(query.get('fbclid'), utm, now)
}

/**
 * takeArrival reads the arrival of the address the visitor opened and then
 * takes `fbclid` and every `utm_*` off the address bar, so a link the visitor
 * shares does not carry the click. It runs once, at app start, before the
 * router reads the address and before any redirect (a store with the "Serve em"
 * question sends `/monte` to `/`). The rest of the query, `?item=` among it,
 * and the hash stay as they came.
 */
export function takeArrival(page: { location: Location; history: History }, now: Date = new Date()): Arrival | null {
  const { location, history } = page
  const arrival = readArrival(location.search, now)
  const query = new URLSearchParams(location.search)
  const carried = [...query.keys()].filter((key) => key === 'fbclid' || key.startsWith('utm_'))
  if (carried.length === 0) return arrival
  for (const key of carried) query.delete(key)
  const search = query.toString()
  history.replaceState(history.state, '', `${location.pathname}${search === '' ? '' : `?${search}`}${location.hash}`)
  return arrival
}

/** isExpired says an arrival is older than its 7 days. A `landedAt` that does not parse counts as expired. */
export function isExpired(arrival: Arrival, now: Date): boolean {
  const landed = Date.parse(arrival.landedAt)
  return Number.isNaN(landed) || now.getTime() - landed > arrivalDays * dayMs
}

/** asMeasurement is what "Fazer pedido" sends for a client who accepted, with the arrival when there is a fresh one. */
export function asMeasurement(arrival: Arrival | null, now: Date): StoreMeasurementInput {
  if (arrival === null || isExpired(arrival, now)) return { consent: true }
  return {
    consent: true,
    ...(arrival.fbclid === undefined ? {} : { fbclid: arrival.fbclid }),
    ...(arrival.utm === undefined ? {} : { utm: arrival.utm }),
    landedAt: arrival.landedAt,
  }
}
