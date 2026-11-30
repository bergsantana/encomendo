import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { createHttpClient } from './http'
import { deleteClientAccount, getClientOrder, getClientProfile, listClientOrders, renameClient } from './me'

const base = 'http://conta.test'
const me = `${base}/api/v1/me`
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'client-1', refresh: async () => false, scope: () => 'acc-1' } })
const orderId = '0190f3c4-5e1a-7b2c-8d3e-0000000000e1'
const profile = { id: 'acc-1', name: 'Ana', emails: ['ana@example.com'], google: false, version: 3 }

function problem(status: number, code: string): Response {
  return HttpResponse.json({ status, code, title: 'Problema' }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

interface Seen {
  method: string
  url: URL
  body: unknown
  authorization: string | null
}

function record(method: 'get' | 'put', path: string, answer: unknown): Seen[] {
  const seen: Seen[] = []
  server.use(
    http[method](`${me}${path}`, async ({ request }) => {
      const text = await request.text()
      seen.push({
        method: request.method,
        url: new URL(request.url),
        body: text === '' ? undefined : JSON.parse(text),
        authorization: request.headers.get('Authorization'),
      })
      return HttpResponse.json(answer as Record<string, unknown>)
    }),
  )
  return seen
}

function first(seen: Seen[]): Seen {
  const found = seen[0]
  if (found === undefined) throw new Error('the call never happened')
  return found
}

describe('the client profile', () => {
  it('reads it with the client token', async () => {
    const seen = record('get', '', profile)

    await expect(getClientProfile(client)).resolves.toEqual(profile)
    expect(first(seen).authorization).toBe('Bearer client-1')
  })

  it('renames with PUT, the name and the version', async () => {
    const seen = record('put', '', { ...profile, name: 'Ana Souza', version: 4 })

    await expect(renameClient(client, { name: 'Ana Souza', version: 3 })).resolves.toMatchObject({ version: 4 })
    expect(first(seen)).toMatchObject({ method: 'PUT', body: { name: 'Ana Souza', version: 3 } })
  })

  it.each([
    [401, 'unauthenticated'],
    [409, 'version_conflict'],
    [403, 'forbidden'],
  ])('maps %i %s', async (status, code) => {
    server.use(http.put(me, () => problem(status, code)))

    await expect(renameClient(client, { name: 'x', version: 1 })).rejects.toMatchObject({ status, code })
  })
})

describe('Minhas encomendas', () => {
  it('lists with the cursor and limit, leaving out what is not set', async () => {
    const seen = record('get', '/orders', { items: [], nextCursor: 'c2' })

    await listClientOrders(client, { cursor: 'c1', limit: 20 })
    await listClientOrders(client)

    expect(Object.fromEntries(first(seen).url.searchParams)).toEqual({ cursor: 'c1', limit: '20' })
    expect(seen[1]?.url.search).toBe('')
  })

  it('reads one order by id', async () => {
    const tracking = { order: { number: 'P-0231' } }
    const seen = record('get', `/orders/${orderId}`, tracking)

    await expect(getClientOrder(client, orderId)).resolves.toEqual(tracking)
    expect(first(seen).authorization).toBe('Bearer client-1')
  })

  it('maps another account\'s order to not_found', async () => {
    server.use(http.get(`${me}/orders/${orderId}`, () => problem(404, 'not_found')))

    await expect(getClientOrder(client, orderId)).rejects.toMatchObject({ status: 404, code: 'not_found' })
  })

  it('refreshes once on a 401 and retries', async () => {
    let token = 'old'
    let refreshes = 0
    const signed = createHttpClient({
      baseUrl: base,
      session: {
        accessToken: () => token,
        refresh: async () => {
          refreshes += 1
          token = 'new'
          return true
        },
        scope: () => 'acc-1',
      },
    })
    server.use(
      http.get(`${me}/orders`, ({ request }) =>
        request.headers.get('Authorization') === 'Bearer new' ? HttpResponse.json({ items: [] }) : problem(401, 'unauthenticated'),
      ),
    )

    await expect(listClientOrders(signed)).resolves.toEqual({ items: [] })
    expect(refreshes).toBe(1)
  })
})

describe('Excluir minha conta', () => {
  it('sends DELETE with the client token and resolves on 204', async () => {
    let seen: { method: string; authorization: string | null } | undefined
    server.use(
      http.delete(me, ({ request }) => {
        seen = { method: request.method, authorization: request.headers.get('Authorization') }
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await expect(deleteClientAccount(client)).resolves.toBeUndefined()
    expect(seen).toEqual({ method: 'DELETE', authorization: 'Bearer client-1' })
  })

  it.each([
    [401, 'unauthenticated'],
    [403, 'forbidden'],
    [429, 'rate_limited'],
  ])('maps %i %s', async (status, code) => {
    server.use(http.delete(me, () => problem(status, code)))

    await expect(deleteClientAccount(client)).rejects.toMatchObject({ status, code })
  })
})
