import { createTabStorage } from '../../storage'

const claimable = /^\/(?:pedido-feito|p\/[A-Za-z0-9_-]{1,200})\/?$/

/** isClaimablePath says a path of the store page is the confirmation or a `/p/{token}` link: the pages that can add an order to the account. */
export function isClaimablePath(path: string): boolean {
  return claimable.test(path.split(/[?#]/, 1)[0] ?? '')
}

/**
 * markClaimNext remembers, for this tab and this store only, that the client
 * is signing in to add the order they came from. It is a flag, never a token:
 * the confirmation page and the `/p/` link already hold the token. It lives in
 * sessionStorage, which survives the round trip to `conta` for Google.
 */
export function markClaimNext(slug: string): void {
  createTabStorage(slug).write('claim-next', true)
}

/** takeClaimNext reads the flag and clears it, so only the first page that asks adds the order. */
export function takeClaimNext(slug: string): boolean {
  const storage = createTabStorage(slug)
  const marked = storage.read<boolean>('claim-next') === true
  if (marked) storage.remove('claim-next')
  return marked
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
