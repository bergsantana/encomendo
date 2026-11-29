import { createTabStorage } from '../../storage'

/** claimIntentMinutes is how long a claim intent stays good. */
export const claimIntentMinutes = 15

/**
 * ClaimIntent is "this client asked to sign in so this order is added to the
 * account". `path` is the page that holds the order's token (`/pedido-feito`
 * or `/p/{token}`); the intent itself never holds more than that page's path.
 */
export interface ClaimIntent {
  path: string
  /** at is when it was written, in milliseconds. */
  at: number
}

const key = 'claim-intent'

/** intentPath is the only two shapes an intent may name; anything else in storage is ignored. */
const intentPath = /^\/(?:pedido-feito|p\/[A-Za-z0-9_-]{1,200})$/

function fresh(intent: ClaimIntent | null, now: number): intent is ClaimIntent {
  return intent !== null && typeof intent.path === 'string' && intentPath.test(intent.path) && typeof intent.at === 'number' && now - intent.at >= 0 && now - intent.at <= claimIntentMinutes * 60_000
}

/**
 * writeClaimIntent records the intent in this tab's sessionStorage, next to
 * the confirmation. It is written only by the two things that ask for it:
 * "Adicionar às minhas encomendas" on `/p/{token}` and "Entrar" on the
 * confirmation. A `volta` is never read as an intent, and the tracking token
 * never goes into a URL for it (docs/adr/0033, tracking tokens are secrets).
 */
export function writeClaimIntent(slug: string, path: string, now: number = Date.now()): void {
  createTabStorage(slug).write(key, { path, at: now } satisfies ClaimIntent)
}

/** peekClaimIntent returns the intent while it is good, without using it up: Entrar reads it to know where to go back. */
export function peekClaimIntent(slug: string, now: number = Date.now()): ClaimIntent | null {
  const intent = createTabStorage(slug).read<ClaimIntent>(key)
  return fresh(intent, now) ? intent : null
}

/**
 * takeClaimIntent uses the intent up when it is good and was written for
 * `path`: the page that holds the token takes it once, so only that page adds
 * the order. An old intent is dropped; one for another path is left for its
 * own page until it expires.
 */
export function takeClaimIntent(slug: string, path: string, now: number = Date.now()): boolean {
  const storage = createTabStorage(slug)
  const intent = storage.read<ClaimIntent>(key)
  if (!fresh(intent, now)) {
    if (intent !== null) storage.remove(key)
    return false
  }
  if (intent.path !== path) return false
  storage.remove(key)
  return true
}

/** tokenOfTrackingUrl reads the token out of the order's own `/p/{token}` link, or returns null. */
export function tokenOfTrackingUrl(url: string | undefined): string | null {
  if (url === undefined) return null
  try {
    const match = /^\/p\/([A-Za-z0-9_-]{1,200})\/?$/.exec(new URL(url).pathname)
    return match?.[1] ?? null
  } catch {
    return null
  }
}
