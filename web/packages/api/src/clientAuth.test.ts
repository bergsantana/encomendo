import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import {
  type ClientSession,
  createClientSessionHolder,
  getClientGoogleNonce,
  loginClientWithGoogle,
  logoutClient,
  refreshClientSession,
  requestClientEmailCode,
  verifyClientEmailCode,
} from './clientAuth'
import { ApiError, createHttpClient } from './http'
import { getClientProfile } from './me'

const base = 'http://loja.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const problemType = { 'Content-Type': 'application/problem+json' }

function session(token: string, id = 'acc-1'): ClientSession {
  return {
    accessToken: token,
    accessExpiresAt: '2026-12-01T12:00:00Z',
    account: { id, name: 'Ana', emails: ['ana@example.com'], google: false, version: 1 },
  }
}

interface Seen {
  authorization: string | null
  body: unknown
}

function record(path: string, answer: Response | (() => Response)): Seen[] {
  const seen: Seen[] = []
  server.use(
    http.post(`${base}${path}`, async ({ request }) => {
      const text = await request.text()
      seen.push({ authorization: request.headers.get('Authorization'), body: text === '' ? undefined : JSON.parse(text) })
      return typeof answer === 'function' ? answer() : answer.clone()
    }),
  )
  return seen
}

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: problemType })
}

/** A client with a live session, to prove the auth calls never use it. */
function signedInClient() {
  const refresh = vi.fn(async () => true)
  const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'client-0', refresh, scope: () => 'acc-0' } })
  return { client, refresh }
}

describe('client sign-in calls', () => {
  it('asks for a code with 202 and no bearer', async () => {
    const { client } = signedInClient()
    const seen = record('/auth/client/email-code', new HttpResponse(null, { status: 202 }))

    await expect(requestClientEmailCode(client, 'ana@example.com')).resolves.toBeUndefined()

    expect(seen[0]).toEqual({ authorization: null, body: { email: 'ana@example.com' } })
  })

  it('verifies a code and returns the session', async () => {
    const { client } = signedInClient()
    const seen = record('/auth/client/email-code/verify', HttpResponse.json(session('t1')))

    await expect(verifyClientEmailCode(client, { email: 'ana@example.com', code: '123456' })).resolves.toMatchObject({ accessToken: 't1' })

    expect(seen[0]).toEqual({ authorization: null, body: { email: 'ana@example.com', code: '123456' } })
  })

  it('sends the googleLink back with the code', async () => {
    const { client } = signedInClient()
    const seen = record('/auth/client/email-code/verify', HttpResponse.json(session('t1')))

    await verifyClientEmailCode(client, { email: 'ana@example.com', code: '123456', googleLink: 'opaque' })

    expect(seen[0]?.body).toEqual({ email: 'ana@example.com', code: '123456', googleLink: 'opaque' })
  })

  it('carries attemptsLeft with invalid_code', async () => {
    const { client, refresh } = signedInClient()
    record('/auth/client/email-code/verify', problem(400, 'invalid_code', { attemptsLeft: 3 }))

    const error = await verifyClientEmailCode(client, { email: 'a@b.com', code: '000000' }).catch((caught: unknown) => caught)

    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: 400, code: 'invalid_code', attemptsLeft: 3 })
    expect(refresh).not.toHaveBeenCalled()
  })

  it.each([
    [400, 'code_expired'],
    [400, 'code_attempts'],
    [429, 'rate_limited'],
  ])('maps %i %s', async (status, code) => {
    const { client } = signedInClient()
    record('/auth/client/email-code/verify', problem(status, code))

    await expect(verifyClientEmailCode(client, { email: 'a@b.com', code: '000000' })).rejects.toMatchObject({ status, code })
  })

  it('asks for a Google nonce and signs in with the ID token', async () => {
    const { client } = signedInClient()
    record('/auth/client/google/nonce', HttpResponse.json({ nonce: 'n1' }))
    const seen = record('/auth/client/google', HttpResponse.json(session('g1')))

    await expect(getClientGoogleNonce(client)).resolves.toEqual({ nonce: 'n1' })
    await expect(loginClientWithGoogle(client, { idToken: 'id-token', nonce: 'n1' })).resolves.toMatchObject({ accessToken: 'g1' })

    expect(seen[0]).toEqual({ authorization: null, body: { idToken: 'id-token', nonce: 'n1' } })
  })

  it('carries email and googleLink with google_needs_email_code', async () => {
    const { client } = signedInClient()
    record('/auth/client/google', problem(409, 'google_needs_email_code', { email: 'ana@example.com', googleLink: 'opaque-link' }))

    await expect(loginClientWithGoogle(client, { idToken: 'x', nonce: 'n' })).rejects.toMatchObject({
      status: 409,
      code: 'google_needs_email_code',
      email: 'ana@example.com',
      googleLink: 'opaque-link',
    })
  })

  it.each(['google_invalid', 'google_email_unverified'])('maps %s', async (code) => {
    const { client } = signedInClient()
    record('/auth/client/google', problem(400, code))

    await expect(loginClientWithGoogle(client, { idToken: 'x', nonce: 'n' })).rejects.toMatchObject({ status: 400, code })
  })

  it('refreshes by cookie with an empty body, anonymously, and does not retry a 401', async () => {
    const { client, refresh } = signedInClient()
    const seen = record('/auth/client/refresh', problem(401, 'unauthenticated'))

    await expect(refreshClientSession(client)).rejects.toMatchObject({ status: 401 })

    expect(seen).toHaveLength(1)
    expect(seen[0]).toEqual({ authorization: null, body: {} })
    expect(refresh).not.toHaveBeenCalled()
  })

  it('logs out with 204, passing the access token when there is one', async () => {
    const { client } = signedInClient()
    const seen = record('/auth/client/logout', new HttpResponse(null, { status: 204 }))

    await logoutClient(client, 'client-0')
    await logoutClient(client, null)

    expect(seen.map((call) => call.authorization)).toEqual(['Bearer client-0', null])
  })

  it('rejects a call to another host through the path check', async () => {
    const { client } = signedInClient()

    await expect(client.post('//evil.example/x', {}, { anonymous: true })).rejects.toThrow('path must start')
  })
})

describe('createClientSessionHolder', () => {
  it('starts signed out and keeps the session in memory only', () => {
    const storage = { getItem: vi.fn(), setItem: vi.fn() }
    vi.stubGlobal('localStorage', storage)
    vi.stubGlobal('sessionStorage', storage)
    const holder = createClientSessionHolder(async () => session('t1'))

    expect(holder.hooks.accessToken()).toBeNull()
    expect(holder.hooks.scope()).toBeNull()
    holder.set(session('t1'))
    expect(holder.hooks.accessToken()).toBe('t1')
    expect(holder.hooks.scope()).toBe('acc-1')
    expect(holder.current()?.account.name).toBe('Ana')
    holder.clear()
    expect(holder.current()).toBeNull()
    expect(storage.setItem).not.toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  it('restores the session on load from the refresh cookie', async () => {
    const holder = createClientSessionHolder(async () => session('t2'))

    await expect(holder.restore()).resolves.toBe(true)

    expect(holder.hooks.accessToken()).toBe('t2')
  })

  it('shares one refresh among concurrent callers', async () => {
    const refresh = vi.fn(async () => session('t3'))
    const holder = createClientSessionHolder(refresh)

    await Promise.all([holder.restore(), holder.hooks.refresh(), holder.hooks.refresh()])
    await holder.restore()

    expect(refresh).toHaveBeenCalledTimes(2) // one shared, then a new one after it settled
  })

  it.each([400, 401, 403])('signs out when the refresh is refused with %i', async (status) => {
    const holder = createClientSessionHolder(async () => {
      throw new ApiError(status, { code: 'unauthenticated' })
    })
    holder.set(session('old'))

    await expect(holder.restore()).resolves.toBe(false)

    expect(holder.current()).toBeNull()
  })

  it.each([0, 429, 503])('keeps the session and rethrows when the refresh fails with %i', async (status) => {
    const failure = new ApiError(status, { title: 'Falhou' })
    const holder = createClientSessionHolder(async () => {
      throw failure
    })
    holder.set(session('old'))

    await expect(holder.restore()).rejects.toBe(failure)

    expect(holder.current()?.accessToken).toBe('old')
  })

  /** deferred makes a refresh the test settles by hand. */
  function deferred() {
    let resolve: (value: ClientSession) => void = () => undefined
    let reject: (reason: unknown) => void = () => undefined
    const promise = new Promise<ClientSession>((done, fail) => {
      resolve = done
      reject = fail
    })
    return { promise, resolve, reject }
  }

  it('drops a refresh that lands after clear(): "Sair" is not undone', async () => {
    const pending = deferred()
    const holder = createClientSessionHolder(() => pending.promise)
    holder.set(session('old'))

    const restoring = holder.restore()
    holder.clear()
    pending.resolve(session('late'))

    await expect(restoring).resolves.toBe(false)
    expect(holder.current()).toBeNull()
    expect(holder.hooks.accessToken()).toBeNull()
  })

  it('keeps a session set during a restore over the older refresh', async () => {
    const pending = deferred()
    const holder = createClientSessionHolder(() => pending.promise)

    const restoring = holder.restore()
    holder.set(session('signed-in-now'))
    pending.resolve(session('older-refresh'))

    await expect(restoring).resolves.toBe(true)
    expect(holder.current()?.accessToken).toBe('signed-in-now')
  })

  it('ignores a refusal that lands after set() or clear()', async () => {
    const refused = deferred()
    const holder = createClientSessionHolder(() => refused.promise)

    const restoring = holder.restore()
    holder.set(session('signed-in-now'))
    refused.reject(new ApiError(401, { code: 'unauthenticated' }))

    await expect(restoring).resolves.toBe(true)
    expect(holder.current()?.accessToken).toBe('signed-in-now')
  })

  it('refreshes once on a 401 and retries the call with the new token', async () => {
    let client = createHttpClient({ baseUrl: base })
    const refresh = vi.fn(() => refreshClientSession(client))
    const holder = createClientSessionHolder(refresh)
    client = createHttpClient({ baseUrl: base, session: holder.hooks })
    holder.set(session('expired'))
    const sent: (string | null)[] = []
    server.use(
      http.get(`${base}/api/v1/me`, ({ request }) => {
        sent.push(request.headers.get('Authorization'))
        return request.headers.get('Authorization') === 'Bearer fresh'
          ? HttpResponse.json(session('x').account)
          : problem(401, 'unauthenticated')
      }),
      http.post(`${base}/auth/client/refresh`, () => HttpResponse.json(session('fresh'))),
    )

    await expect(getClientProfile(client)).resolves.toMatchObject({ id: 'acc-1' })

    expect(sent).toEqual(['Bearer expired', 'Bearer fresh'])
    expect(refresh).toHaveBeenCalledTimes(1)
  })

  it('does not retry a second 401 after the refresh', async () => {
    let client = createHttpClient({ baseUrl: base })
    const holder = createClientSessionHolder(() => refreshClientSession(client))
    client = createHttpClient({ baseUrl: base, session: holder.hooks })
    holder.set(session('expired'))
    let calls = 0
    server.use(
      http.get(`${base}/api/v1/me`, () => {
        calls += 1
        return problem(401, 'unauthenticated')
      }),
      http.post(`${base}/auth/client/refresh`, () => HttpResponse.json(session('fresh'))),
    )

    await expect(getClientProfile(client)).rejects.toMatchObject({ status: 401 })

    expect(calls).toBe(2)
  })
})
