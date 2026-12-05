/**
 * The only code in the web workspace that talks HTTP. Stores call the typed
 * functions built on top of this client; components and views never do.
 */
import type { components } from './types/schema'

/** StoreQuote is the price, deposit and date the server computed for a store page cart (ADR 0033). */
type StoreQuote = components['schemas']['StoreQuote']
/** ShippingQuote is the frete options of a `shipping_quote_changed` refusal (ADR 0038). */
type ShippingQuote = components['schemas']['ShippingQuote']
/** AudiencePreview is the count and cost of an `audience_changed` refusal (ADR 0043, phase 5). */
type AudiencePreview = components['schemas']['AudiencePreview']
/** PaymentOpenItem is one kind of open thing, with its count, of an `account_in_use` refusal (ADR 0047). */
type PaymentOpenItem = components['schemas']['PaymentOpenItem']

/** One invalid field from a 400 problem response. */
export interface FieldIssue {
  field: string
  /** pt-BR text that can be shown next to the field. */
  message: string
}

/** Reference names a row a refusal is about: the kits holding an item (`item_in_kit`), or the archived items in a kit (`item_archived`). */
export interface Reference {
  id: string
  name: string
}

/** Guard names the rule that stopped an order's move: the deposit, the items arriving, or the balance (`guard_failed`). */
export type Guard = 'deposit_unpaid' | 'items_not_ready' | 'balance_unpaid'

/** Fields of an RFC 9457 problem+json body. */
export interface ProblemBody {
  type?: string
  title?: string
  status?: number
  code?: string
  detail?: string
  instance?: string
  errors?: FieldIssue[]
  references?: Reference[]
  guard?: Guard
  /** quote is the new quote of a `store_quote_changed` refusal. */
  quote?: StoreQuote
  /** shippingQuote is the frete options as they are now, with a `shipping_quote_changed` refusal. */
  shippingQuote?: ShippingQuote
  /** attemptsLeft is how many tries an `invalid_code` refusal leaves the code. */
  attemptsLeft?: number
  /** email is where a `google_needs_email_code` refusal sent the code. */
  email?: string
  /** googleLink is the opaque link a `google_needs_email_code` refusal asks the verify call to send back. */
  googleLink?: string
  /** retryAt is when Meta allows the next budget change, with a `budget_change_limit` refusal (ADR 0043). */
  retryAt?: string
  /** audiencePreview is the campaign's count and cost as they are now, with an `audience_changed` refusal (ADR 0043). */
  audiencePreview?: AudiencePreview
  /** openItems is what keeps the Asaas account in use, with an `account_in_use` refusal (ADR 0047). */
  openItems?: PaymentOpenItem[]
}

/**
 * ApiError is thrown for every non-2xx response and for network failures.
 * Branch on `code`, never on `title`: codes are stable, titles are wording.
 */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly title: string
  readonly detail: string | undefined
  readonly fieldIssues: FieldIssue[]
  /** references are the rows a refusal names: the kits of an `item_in_kit`, the archived items of an `item_archived`, the orders of an `account_in_use` (id and number). */
  readonly references: Reference[]
  /** guard is which guard did not hold, with a `guard_failed` refusal. */
  readonly guard: Guard | undefined
  /** quote is the new quote when the code is `store_quote_changed`: nothing was saved, show these values. */
  readonly quote: StoreQuote | undefined
  /** shippingQuote is the new frete options when the code is `shipping_quote_changed`: the order was not saved, show these prices. */
  readonly shippingQuote: ShippingQuote | undefined
  /** attemptsLeft is the tries left on the code, with `invalid_code`. */
  readonly attemptsLeft: number | undefined
  /** email is the address the code went to, with `google_needs_email_code`. */
  readonly email: string | undefined
  /** googleLink is what to send back with the code, with `google_needs_email_code`. */
  readonly googleLink: string | undefined
  /** retryAt is when the next budget change is allowed, with `budget_change_limit`: an instant, to show in the store's time zone. */
  readonly retryAt: string | undefined
  /** audiencePreview is the new count and cost when the code is `audience_changed`: nothing was sent, show these numbers (ADR 0043). */
  readonly audiencePreview: AudiencePreview | undefined
  /** openItems are the kinds of open thing, with counts, behind an `account_in_use` refusal (ADR 0047); empty for any other error. */
  readonly openItems: PaymentOpenItem[]
  /** retryAfterSeconds is the wait a 429 asks for, from its Retry-After header. */
  readonly retryAfterSeconds: number | undefined

  constructor(status: number, body: ProblemBody, retryAfterSeconds?: number) {
    super(body.title ?? `HTTP ${status}`)
    this.name = 'ApiError'
    this.status = status
    this.code = body.code ?? (status === 0 ? 'network' : 'unknown')
    this.title = body.title ?? 'Erro inesperado'
    this.detail = body.detail
    this.fieldIssues = body.errors ?? []
    this.references = body.references ?? []
    this.guard = body.guard
    this.quote = body.quote
    this.shippingQuote = body.shippingQuote
    this.attemptsLeft = body.attemptsLeft
    this.email = body.email
    this.googleLink = body.googleLink
    this.retryAt = body.retryAt
    this.audiencePreview = body.audiencePreview
    this.openItems = body.openItems ?? []
    this.retryAfterSeconds = retryAfterSeconds
  }
}

/**
 * SessionHooks connect the client to the app's session. The client never
 * stores a token itself: it asks for the current one on every request, so a
 * refresh or a tenant switch applies to the next call without rebuilding it.
 */
export interface SessionHooks {
  /** accessToken returns the bearer token to send, or null when signed out. */
  accessToken(): string | null
  /**
   * refresh trades the refresh cookie for a new access token and resolves
   * whether there is a token to retry with: false once the session is over,
   * e.g. when /auth/refresh refuses with 400, 401 or 403. Offline, 429 and
   * 5xx must reject with their own error and keep the session (ADR 0012).
   * Concurrent calls must share one refresh: the refresh token rotates on
   * every use, and two refreshes in flight revoke the whole session family
   * (ADR 0010, ADR 0013).
   */
  refresh(): Promise<boolean>
  /**
   * scope names the session a call is made for, such as the user and the
   * store, or null when signed out. A call is retried only under the scope it
   * was sent with, so a write meant for one store never runs in another
   * after a switch, nor as another user after a login elsewhere (ADR 0012).
   */
  scope(): string | null
}

/** HttpClientOptions configure one client; the admin and store apps each build their own. */
export interface HttpClientOptions {
  /** Prefix for every path, e.g. "" for same-origin or "https://api.encomendo.com.br". */
  baseUrl: string
  /** Injected for tests; defaults to the global fetch. */
  fetch?: typeof fetch
  /**
   * session makes the client send the access token and refresh it once on a
   * 401. Leave it out for a client that only calls public routes; otherwise
   * mark the individual calls that must not carry the token as `anonymous`.
   */
  session?: SessionHooks
  /** timeoutMs is how long a call may take before it fails like a lost connection. Defaults to 30 s. */
  timeoutMs?: number
  /**
   * onProblem sees every problem answer (a non-2xx response, not a lost
   * connection) to a call that is not `anonymous`, just before the call
   * throws it. The app uses it for answers that mean the same on any screen,
   * such as `tenant_suspended` (ADR 0022). If it throws, the error is ignored and the call still throws the ApiError.
   */
  onProblem?: (error: ApiError) => void
}

// The same timeout as Android. ADR 0013 sizes its 2-minute refresh retry
// window on it, and without it a hung refresh would hold the cross-tab lock.
const defaultTimeoutMs = 30_000

/** RequestOptions are fetch options plus the client's own flags. */
export interface RequestOptions extends Omit<RequestInit, 'method' | 'body'> {
  /**
   * anonymous sends no bearer token and never refreshes on a 401. Use it for
   * every /auth call: sign-up and login authenticate with a password, and
   * refresh, switch-tenant and logout with the refresh cookie (ADR 0010).
   * A 401 from those means a wrong password or a dead refresh token, so
   * refreshing would loop or present a rotated token. Logout may still pass
   * the access token in `headers` so the API revokes it at once.
   */
  anonymous?: boolean
}

/**
 * HttpClient is what every packages/api function takes. Each method resolves
 * with the parsed JSON body (undefined for a bodiless 202 or 204) and throws ApiError for any
 * non-2xx response or network failure.
 */
export interface HttpClient {
  get<T>(path: string, options?: RequestOptions): Promise<T>
  post<T>(path: string, body: unknown, options?: RequestOptions): Promise<T>
  put<T>(path: string, body: unknown, options?: RequestOptions): Promise<T>
  patch<T>(path: string, body: unknown, options?: RequestOptions): Promise<T>
  delete<T>(path: string, options?: RequestOptions): Promise<T>
}

/** Call is one request as the caller asked for it; a retry sends it again unchanged. */
interface Call {
  method: string
  path: string
  body: unknown
  init: RequestInit
}

/**
 * createHttpClient returns a JSON client that turns problem+json into
 * ApiError. With session hooks it sends the access token and, on a 401,
 * renews it once and retries once; a second 401 is thrown to the caller.
 */
export function createHttpClient(options: HttpClientOptions): HttpClient {
  // Looked up on every call, not captured once, so test mocks and polyfills
  // installed after the client is created still apply.
  const doFetch: typeof fetch = options.fetch ?? ((input, init) => globalThis.fetch(input, init))
  const timeoutMs = options.timeoutMs ?? defaultTimeoutMs

  async function send(call: Call, token: string | null): Promise<Response> {
    const headers = new Headers(call.init.headers)
    headers.set('Accept', 'application/json, application/problem+json')
    if (call.body !== undefined) headers.set('Content-Type', 'application/json')
    if (token !== null) headers.set('Authorization', `Bearer ${token}`)

    try {
      return await doFetch(options.baseUrl + call.path, {
        ...call.init,
        method: call.method,
        headers,
        credentials: 'include', // the refresh cookie is httpOnly
        body: call.body === undefined ? null : JSON.stringify(call.body),
        signal: withTimeout(call.init.signal, timeoutMs),
      })
    } catch {
      throw new ApiError(0, { title: 'Sem conexão com o servidor' })
    }
  }

  // A hook that throws must never replace the real error the caller needs.
  function notify(failure: ApiError): void {
    try {
      options.onProblem?.(failure)
    } catch {
      // Ignored on purpose: see above.
    }
  }

  async function request<T>(method: string, path: string, body: unknown, requestOptions: RequestOptions = {}): Promise<T> {
    assertPath(path)
    const { anonymous = false, ...init } = requestOptions
    const call: Call = { method, path, body, init }
    const session = anonymous ? undefined : options.session

    const sent = session?.accessToken() ?? null
    const sentFor = session?.scope() ?? null
    let response = await send(call, sent)
    if (response.status === 401 && session !== undefined && (await renew(session, sent)) && session.scope() === sentFor) {
      response = await send(call, session.accessToken())
    }

    if (!response.ok) {
      const failure = new ApiError(response.status, await readProblem(response), retryAfter(response))
      if (!anonymous) notify(failure)
      throw failure
    }
    return readBody<T>(response)
  }

  return {
    get: (path, requestOptions) => request('GET', path, undefined, requestOptions),
    post: (path, body, requestOptions) => request('POST', path, body, requestOptions),
    put: (path, body, requestOptions) => request('PUT', path, body, requestOptions),
    patch: (path, body, requestOptions) => request('PATCH', path, body, requestOptions),
    delete: (path, requestOptions) => request('DELETE', path, undefined, requestOptions),
  }
}

/**
 * renew gets a token to retry with after a 401. When another request already
 * refreshed while this one was in flight, its new token is reused: refreshing
 * again would rotate the refresh cookie for nothing (ADR 0012).
 */
async function renew(session: SessionHooks, sent: string | null): Promise<boolean> {
  const current = session.accessToken()
  if (current !== null && current !== sent) return true
  return session.refresh()
}

/**
 * assertPath refuses a path that does not start with a single "/": glued to
 * the base URL, ".evil.example/x" or "//evil.example" would name another host
 * and hand it the bearer token.
 */
function assertPath(path: string): void {
  if (!path.startsWith('/') || path.startsWith('//')) throw new Error(`path must start with a single /: ${path}`)
}

/** withTimeout aborts the call after `ms`, or earlier if the caller's own signal aborts. */
function withTimeout(callerSignal: AbortSignal | null | undefined, ms: number): AbortSignal {
  const timeout = AbortSignal.timeout(ms)
  return callerSignal ? AbortSignal.any([callerSignal, timeout]) : timeout
}

/** retryAfter reads Retry-After as whole seconds, at least 1, the only form the API sends (ADR 0013). */
function retryAfter(response: Response): number | undefined {
  const seconds = Number(response.headers.get('Retry-After') ?? Number.NaN)
  return Number.isInteger(seconds) && seconds >= 1 ? seconds : undefined
}

/**
 * readBody parses a success body. Only 202 and 204, the answers the contract
 * gives without a body, may be empty, and resolve undefined. Anything else
 * that is empty, stops arriving (the timeout also covers it) or is not JSON,
 * such as a web page from a server without the API, is an answer the app
 * cannot use: it fails like a lost connection, so callers only ever see
 * ApiError and never an undefined session.
 */
async function readBody<T>(response: Response): Promise<T> {
  try {
    const text = await response.text()
    if (text === '' && (response.status === 202 || response.status === 204)) return undefined as T
    return JSON.parse(text) as T
  } catch {
    throw new ApiError(0, { title: 'Sem conexão com o servidor' })
  }
}

async function readProblem(response: Response): Promise<ProblemBody> {
  const type = response.headers.get('Content-Type') ?? ''
  if (!type.includes('json')) return { status: response.status }
  try {
    return (await response.json()) as ProblemBody
  } catch {
    return { status: response.status }
  }
}
