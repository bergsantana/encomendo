import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { ApiError, createHttpClient } from './http'
import { newIdempotencyKey } from './idempotency'
import { adjustStock, inventoryToday, listStock, listStockMovements, recordStockCount, recordStockEntry, setStockMinimum } from './inventory'

/** at reads a recorded call, failing the test with a clear message when it never happened. */
function at<T>(list: readonly T[], index = 0): T {
  const found = list[index]
  if (found === undefined) throw new Error(`call ${index} never happened`)
  return found
}

const base = 'http://api.test'
const admin = `${base}/api/v1/admin`
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const stockItemId = '0190f3c4-5e1a-7b2c-8d3e-0000000000e1'
const catalogItemId = '0190f3c4-5e1a-7b2c-8d3e-0000000000e2'
const choiceId = '0190f3c4-5e1a-7b2c-8d3e-0000000000e3'

const stockItem = {
  id: stockItemId,
  catalogItemId,
  name: 'Camiseta',
  choices: [{ optionId: '0190f3c4-5e1a-7b2c-8d3e-0000000000e4', choiceId, name: 'Tamanho', label: 'M' }],
  onHand: 10,
  reserved: 2,
  available: 8,
  minQuantity: 5,
  low: false,
  version: 3,
}

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

/** record answers a route and keeps what the call sent: the URL, the body and two headers. */
function record(method: 'get' | 'post' | 'put', path: string, answer: unknown, status = 200) {
  const seen: { url: URL; body: unknown; authorization: string | null; key: string | null }[] = []
  server.use(
    http[method](`${admin}${path}`, async ({ request }) => {
      const text = await request.text()
      seen.push({
        url: new URL(request.url),
        body: text === '' ? undefined : JSON.parse(text),
        authorization: request.headers.get('Authorization'),
        key: request.headers.get('Idempotency-Key'),
      })
      return HttpResponse.json(answer as Record<string, unknown>, { status })
    }),
  )
  return seen
}

describe('listStock', () => {
  const answer = { items: [stockItem], review: [] }

  it('reads the stock with the token and no query', async () => {
    const seen = record('get', '/inventory/stock', answer)

    await expect(listStock(client)).resolves.toEqual(answer)
    expect(at(seen)).toMatchObject({ authorization: 'Bearer access-1' })
    expect(at(seen).url.search).toBe('')
  })

  it('sends the search and the low filter, and keeps low=false', async () => {
    const seen = record('get', '/inventory/stock', answer)

    await listStock(client, { q: 'camiseta', low: true })
    await listStock(client, { low: false })

    expect(Object.fromEntries(at(seen, 0).url.searchParams)).toEqual({ q: 'camiseta', low: 'true' })
    expect(Object.fromEntries(at(seen, 1).url.searchParams)).toEqual({ low: 'false' })
  })

  it('throws stock_disabled when the store has Estoque off', async () => {
    server.use(http.get(`${admin}/inventory/stock`, () => problem(409, 'stock_disabled')))
    const failure = await listStock(client).catch((error: unknown) => error)
    expect(failure).toBeInstanceOf(ApiError)
    expect(failure).toMatchObject({ status: 409, code: 'stock_disabled' })
  })
})

describe('listStockMovements', () => {
  it('reads a page of movements with the cursor and the limit', async () => {
    const page = { items: [{ id: choiceId, kind: 'entry', quantity: 3, at: '2026-11-28T10:00:00Z', by: null }], nextCursor: 'n1' }
    const seen = record('get', `/inventory/stock/${stockItemId}/movements`, page)

    await expect(listStockMovements(client, stockItemId, { cursor: 'c1', limit: 20 })).resolves.toEqual(page)
    expect(Object.fromEntries(at(seen).url.searchParams)).toEqual({ cursor: 'c1', limit: '20' })
  })

  it('asks for the first page with no query', async () => {
    const seen = record('get', `/inventory/stock/${stockItemId}/movements`, { items: [] })
    await listStockMovements(client, stockItemId)
    expect(at(seen).url.search).toBe('')
  })

  it('throws not_found for an unknown item', async () => {
    server.use(http.get(`${admin}/inventory/stock/${stockItemId}/movements`, () => problem(404, 'not_found')))
    await expect(listStockMovements(client, stockItemId)).rejects.toMatchObject({ status: 404, code: 'not_found' })
  })
})

describe('recordStockEntry', () => {
  const body = { catalogItemId, choiceIds: [choiceId], quantity: 4, note: 'Caixa nova' }

  it('posts the entry with the idempotency key and returns the item', async () => {
    const seen = record('post', '/inventory/entries', stockItem, 201)
    const key = newIdempotencyKey()

    await expect(recordStockEntry(client, body, key)).resolves.toEqual(stockItem)
    expect(at(seen)).toMatchObject({ body, key })
  })

  it('keeps the same key on a retry after a lost answer', async () => {
    const keys: (string | null)[] = []
    server.use(
      http.post(`${admin}/inventory/entries`, ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        return keys.length === 1 ? HttpResponse.error() : HttpResponse.json(stockItem, { status: 201 })
      }),
    )
    const key = newIdempotencyKey()

    await expect(recordStockEntry(client, body, key)).rejects.toMatchObject({ status: 0 })
    await expect(recordStockEntry(client, body, key)).resolves.toEqual(stockItem)
    expect(keys).toEqual([key, key])
  })

  it.each([
    [400, 'invalid'],
    [404, 'not_found'],
    [409, 'stock_disabled'],
    [409, 'conflict'],
    [422, 'idempotency_key_reused'],
  ])('maps %s %s to ApiError', async (status, code) => {
    server.use(http.post(`${admin}/inventory/entries`, () => problem(status, code)))
    await expect(recordStockEntry(client, body, newIdempotencyKey())).rejects.toMatchObject({ status, code })
  })
})

describe('adjustStock', () => {
  const body = { onHand: 7, reason: 'loss' as const, note: 'Quebrou', version: 3 }

  it('posts the new quantity, the reason and the version, with no idempotency key', async () => {
    const seen = record('post', `/inventory/stock/${stockItemId}/adjustments`, { ...stockItem, onHand: 7, version: 4 })

    await expect(adjustStock(client, stockItemId, body)).resolves.toMatchObject({ onHand: 7, version: 4 })
    expect(at(seen)).toMatchObject({ body, key: null })
  })

  it('carries the field issue of a quantity below what is reserved', async () => {
    server.use(
      http.post(`${admin}/inventory/stock/${stockItemId}/adjustments`, () =>
        problem(400, 'invalid', { errors: [{ field: 'onHand', message: 'A quantidade não pode ficar abaixo do reservado (2).' }] }),
      ),
    )
    const failure = await adjustStock(client, stockItemId, body).catch((error: unknown) => error)
    expect(failure).toMatchObject({ code: 'invalid', fieldIssues: [{ field: 'onHand' }] })
  })

  it.each([
    [409, 'version_conflict'],
    [409, 'not_enough_stock'],
    [409, 'stock_disabled'],
  ])('maps %s %s to ApiError', async (status, code) => {
    server.use(http.post(`${admin}/inventory/stock/${stockItemId}/adjustments`, () => problem(status, code)))
    await expect(adjustStock(client, stockItemId, body)).rejects.toMatchObject({ status, code })
  })
})

describe('setStockMinimum', () => {
  it('puts the minimum and the version', async () => {
    const seen = record('put', `/inventory/stock/${stockItemId}/minimum`, { ...stockItem, minQuantity: 9, low: true })

    await expect(setStockMinimum(client, stockItemId, { minQuantity: 9, version: 3 })).resolves.toMatchObject({ minQuantity: 9, low: true })
    expect(at(seen).body).toEqual({ minQuantity: 9, version: 3 })
  })

  it('sends null to remove the warning', async () => {
    const seen = record('put', `/inventory/stock/${stockItemId}/minimum`, { ...stockItem, minQuantity: null })

    await setStockMinimum(client, stockItemId, { minQuantity: null, version: 3 })
    expect(at(seen).body).toEqual({ minQuantity: null, version: 3 })
  })

  it('throws version_conflict when someone saved first', async () => {
    server.use(http.put(`${admin}/inventory/stock/${stockItemId}/minimum`, () => problem(409, 'version_conflict')))
    await expect(setStockMinimum(client, stockItemId, { minQuantity: 1, version: 2 })).rejects.toMatchObject({ status: 409, code: 'version_conflict' })
  })
})

describe('recordStockCount', () => {
  const body = { lines: [{ stockItemId, counted: 9, version: 3 }] }

  it('posts the lines with the idempotency key and returns the adjusted items', async () => {
    const answer = { adjusted: [{ ...stockItem, onHand: 9, version: 4 }] }
    const seen = record('post', '/inventory/counts', answer)
    const key = newIdempotencyKey()

    await expect(recordStockCount(client, body, key)).resolves.toEqual(answer)
    expect(at(seen)).toMatchObject({ body, key })
  })

  it('throws stock_moved with the items that moved', async () => {
    server.use(http.post(`${admin}/inventory/counts`, () => problem(409, 'stock_moved', { references: [{ id: stockItemId, name: 'Camiseta · Tamanho: M' }] })))

    const failure = await recordStockCount(client, body, newIdempotencyKey()).catch((error: unknown) => error)
    expect(failure).toMatchObject({ status: 409, code: 'stock_moved', references: [{ id: stockItemId, name: 'Camiseta · Tamanho: M' }] })
  })

  it('carries the field issue of a row counted below what is reserved', async () => {
    server.use(http.post(`${admin}/inventory/counts`, () => problem(400, 'invalid', { errors: [{ field: 'lines[0].counted', message: 'abaixo do reservado' }] })))
    await expect(recordStockCount(client, body, newIdempotencyKey())).rejects.toMatchObject({ code: 'invalid', fieldIssues: [{ field: 'lines[0].counted' }] })
  })
})

describe('inventoryToday', () => {
  it("reads Hoje's low stock", async () => {
    const answer = { low: [{ ...stockItem, low: true }] }
    record('get', '/inventory/today', answer)
    await expect(inventoryToday(client)).resolves.toEqual(answer)
  })

  it('throws forbidden for a role without inventory:adjust', async () => {
    server.use(http.get(`${admin}/inventory/today`, () => problem(403, 'forbidden')))
    await expect(inventoryToday(client)).rejects.toMatchObject({ status: 403, code: 'forbidden' })
  })
})
