import { type ClientSessionHolder, createClientSessionHolder, createHttpClient, refreshClientSession, type StoreCallOptions } from '@encomendo/api'

// The refresh call has no session hooks: it authenticates with the client
// refresh cookie, and a 401 from it must never trigger another refresh.
const refreshClient = createHttpClient({ baseUrl: window.location.origin })

/**
 * clientSession is the ONE client session of this page. The access token lives
 * in its closure only (ADR 0033); `main.ts` restores it on load, best effort,
 * and a failure keeps the visitor anonymous.
 */
export const clientSession: ClientSessionHolder = createClientSessionHolder(() => refreshClientSession(refreshClient))

/**
 * api is the store app's HTTP client. It is same-origin: nginx and the dev
 * proxy route /api and /auth to the backend, so the client cookie just works.
 * Store calls are anonymous unless `callOptions` says the client is signed in.
 */
export const api = createHttpClient({ baseUrl: window.location.origin, session: clientSession.hooks })

/**
 * callOptions says whether a store call carries the client session. Only a
 * client that is really signed in sends it, so an anonymous visitor never
 * triggers a refresh (ADR 0033).
 */
export function callOptions(): StoreCallOptions {
  return { signedIn: clientSession.current() !== null }
}
