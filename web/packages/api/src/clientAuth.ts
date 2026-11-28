import { ApiError, type HttpClient, type SessionHooks } from './http'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** ClientSession is a signed-in client: the access token (memory only), its expiry and the account. */
export type ClientSession = Schemas['ClientSession']
/** ClientProfile is the client's account: name, emails, whether Google signs in to it, and its version. */
export type ClientProfile = Schemas['ClientProfile']
/** ClientVerifyCodeRequest is the body of POST /auth/client/email-code/verify. */
export type ClientVerifyCodeRequest = Schemas['ClientVerifyCodeRequest']
/** ClientGoogleRequest is the body of POST /auth/client/google. */
export type ClientGoogleRequest = Schemas['ClientGoogleRequest']
/** GoogleNonce is the single-use nonce the Google sign-in binds its ID token to. */
export type GoogleNonce = Schemas['GoogleNonce']

// Every call here is anonymous: client sign-in authenticates with a code, a
// Google token or the client refresh cookie, never the access token, and a
// 401 from it must not trigger a refresh (ADR 0033). The browser adds the
// Origin header the API checks; the app never sets it.

/**
 * requestClientEmailCode calls POST /auth/client/email-code, which emails a
 * 6-digit code valid for 10 minutes. It answers 202 for any email, so the
 * answer never tells who has an account; too many asks throw `rate_limited`.
 */
export async function requestClientEmailCode(client: HttpClient, email: string): Promise<void> {
  await client.post<unknown>('/auth/client/email-code', { email }, { anonymous: true })
}

/**
 * verifyClientEmailCode calls POST /auth/client/email-code/verify and starts
 * the client session. A wrong code throws `invalid_code` with `attemptsLeft`;
 * an old one `code_expired`; too many tries `code_attempts`. After a
 * `google_needs_email_code` answer, send its `googleLink` back with the code.
 */
export function verifyClientEmailCode(client: HttpClient, body: ClientVerifyCodeRequest): Promise<ClientSession> {
  return client.post<ClientSession>('/auth/client/email-code/verify', body, { anonymous: true })
}

/** getClientGoogleNonce calls POST /auth/client/google/nonce; ask for one per Google sign-in attempt. */
export function getClientGoogleNonce(client: HttpClient): Promise<GoogleNonce> {
  return client.post<GoogleNonce>('/auth/client/google/nonce', {}, { anonymous: true })
}

/**
 * loginClientWithGoogle calls POST /auth/client/google with the ID token and
 * the nonce. `google_invalid` and `google_email_unverified` are refusals; a
 * `google_needs_email_code` answer means a code was sent to the error's
 * `email`, and its `googleLink` goes to verifyClientEmailCode.
 */
export function loginClientWithGoogle(client: HttpClient, body: ClientGoogleRequest): Promise<ClientSession> {
  return client.post<ClientSession>('/auth/client/google', body, { anonymous: true })
}

/**
 * refreshClientSession calls POST /auth/client/refresh, which reads the client
 * refresh cookie and rotates it. A refusal (400, 401, 403) means the client
 * is signed out.
 */
export function refreshClientSession(client: HttpClient): Promise<ClientSession> {
  return client.post<ClientSession>('/auth/client/refresh', {}, { anonymous: true })
}

/**
 * logoutClient calls POST /auth/client/logout, which revokes the cookie's
 * family and answers 204 either way. Passing the access token makes the API
 * stop it at once instead of at its expiry.
 */
export async function logoutClient(client: HttpClient, accessToken: string | null): Promise<void> {
  const headers: Record<string, string> = accessToken === null ? {} : { Authorization: `Bearer ${accessToken}` }
  await client.post<unknown>('/auth/client/logout', {}, { anonymous: true, headers })
}

/** ClientSessionHolder keeps the client session in memory and gives the HTTP client its hooks. */
export interface ClientSessionHolder {
  /** hooks go to `createHttpClient({ session })`: the token, one shared refresh and the account as the scope. */
  readonly hooks: SessionHooks
  /** current is the signed-in session, or null. */
  current(): ClientSession | null
  /** set stores the session a sign-in or a refresh returned. */
  set(session: ClientSession): void
  /** clear drops the session, for "Sair". */
  clear(): void
  /**
   * restore runs the refresh on load, so a client whose cookie is alive is
   * signed in again. It resolves whether there is a session. Offline, 429 and
   * 5xx reject and keep what the holder has.
   */
  restore(): Promise<boolean>
}

/**
 * createClientSessionHolder builds the holder. The access token lives in a
 * closure variable only: it is never written to localStorage, sessionStorage,
 * a cookie or a URL, so a script on another store host cannot read it
 * (ADR 0033). `refresh` is what trades the cookie for a session, normally
 * `() => refreshClientSession(client)`; it is passed in so the holder can be
 * created before the client that uses its hooks.
 *
 * Concurrent refreshes share one call: the refresh cookie rotates on every
 * use, and two in flight would revoke the family. `set` and `clear` win over
 * a refresh already in flight: its answer is dropped.
 */
export function createClientSessionHolder(refresh: () => Promise<ClientSession>): ClientSessionHolder {
  let session: ClientSession | null = null
  let inFlight: Promise<boolean> | null = null
  // Bumped by set() and clear(): a refresh that started before either must
  // not undo it. A "Sair" while a refresh is in flight would otherwise sign
  // the client back in when the refresh lands, and a sign-in would be
  // overwritten by an older refresh.
  let generation = 0

  async function renew(): Promise<boolean> {
    const started = generation
    try {
      const next = await refresh()
      if (started === generation) session = next
      return session !== null
    } catch (error) {
      if (started !== generation) return session !== null
      if (!isRefusal(error)) throw error
      session = null
      return false
    }
  }

  function restore(): Promise<boolean> {
    inFlight ??= renew().finally(() => {
      inFlight = null
    })
    return inFlight
  }

  return {
    hooks: {
      accessToken: () => session?.accessToken ?? null,
      refresh: restore,
      scope: () => session?.account.id ?? null,
    },
    current: () => session,
    set: (next) => {
      generation += 1
      session = next
    },
    clear: () => {
      generation += 1
      session = null
    },
    restore,
  }
}

/** isRefusal is true for the answers that end a session: 400, 401 and 403 from /auth/client/refresh. */
function isRefusal(error: unknown): boolean {
  return error instanceof ApiError && (error.status === 400 || error.status === 401 || error.status === 403)
}
