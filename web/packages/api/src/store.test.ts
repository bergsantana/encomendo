import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { ApiError, createHttpClient } from './http'
import {
  checkStorePayment,
  claimStoreOrder,
  getStoreCatalog,
  getStoreKit,
  getStorePage,
  getStorePrivacy,
  getStorePayment,
  getStoreTracking,
  payStoreOrderWithCard,
  payStoreOrderWithPix,
  placeStoreOrder,
  quoteStoreOrder,
  quoteStoreShipping,
} from './store'
import type { StoreOrderRequest, StoreQuote } from './store'

const base = 'http://loja.test'
const store = `${base}/api/v1/store`
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const refresh = vi.fn(async () => false)
const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'client-1', refresh, scope: () => 'cliente-1' } })

const kitId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a1'
const itemId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a2'
const fitsId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a3'

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

interface Seen {
  url: URL
  body: unknown
  authorization: string | null
  key: string | null
}

/** record answers a store route and keeps what the call sent. */
function record(method: 'get' | 'post', path: string, answer: unknown, status = 200): Seen[] {
  const seen: Seen[] = []
  server.use(
    http[method](`${store}${path}`, async ({ request }) => {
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

function first(seen: Seen[]): Seen {
  const found = seen[0]
  if (found === undefined) throw new Error('the call never happened')
  return found
}

const money = (cents: number) => ({ cents, currency: 'BRL' })
const quote: StoreQuote = {
  lines: [],
  total: money(90000),
  deposit: money(45000),
  depositPercent: 50,
  noDepositDue: false,
  readyBy: '2026-12-12',
  freightToAgree: false,
}
const orderBody: StoreOrderRequest = {
  lines: [{ itemId, quantity: 2 }],
  handover: 'pickup',
  contact: { name: 'Ana Souza', phone: '92991234567', document: { kind: 'cpf', value: '52998224725' } },
  expected: { totalCents: 90000, readyBy: '2026-12-12' },
}

describe('public store reads', () => {
  it('reads the page on GET /store/page', async () => {
    const seen = record('get', '/page', { published: true, name: 'Alta RPM', colour: 'grafite' })

    await expect(getStorePage(client)).resolves.toMatchObject({ name: 'Alta RPM' })
    expect(first(seen).url.search).toBe('')
  })

  it('reads the catalog with and without the "Serve em" filter', async () => {
    const seen = record('get', '/catalog', { categories: [], items: [], kits: [] })

    await getStoreCatalog(client)
    await getStoreCatalog(client, fitsId)

    expect(first(seen).url.search).toBe('')
    expect(seen[1]?.url.searchParams.get('fits')).toBe(fitsId)
  })

  it('reads the privacy notice data anonymously, for an unpublished store too', async () => {
    refresh.mockClear()
    const seen = record('get', '/privacy', { storeName: 'Alta RPM', updatedOn: '2026-12-04', retentionMonths: 12 })

    await expect(getStorePrivacy(client)).resolves.toMatchObject({ storeName: 'Alta RPM', retentionMonths: 12 })

    expect(first(seen).authorization).toBeNull()
    expect(refresh).not.toHaveBeenCalled()
  })

  it('reads a kit by id', async () => {
    record('get', `/kits/${kitId}`, { id: kitId, name: 'Kit Pro' })

    await expect(getStoreKit(client, kitId)).resolves.toMatchObject({ name: 'Kit Pro' })
  })

  it.each([
    ['store_not_found', 404],
    ['store_not_published', 404],
  ])('maps %s', async (code, status) => {
    server.use(http.get(`${store}/catalog`, () => problem(status, code)))

    await expect(getStoreCatalog(client)).rejects.toMatchObject({ status, code })
  })

  it('maps a kit no longer offered to not_found', async () => {
    server.use(http.get(`${store}/kits/${kitId}`, () => problem(404, 'not_found')))

    await expect(getStoreKit(client, kitId)).rejects.toMatchObject({ code: 'not_found' })
  })
})

describe('anonymous and signed-in calls', () => {
  it('sends no Authorization and never refreshes by default', async () => {
    refresh.mockClear()
    const seen = record('get', '/page', { published: false })
    server.use(http.get(`${store}/catalog`, () => problem(401, 'unauthenticated')))

    await getStorePage(client)
    await expect(getStoreCatalog(client)).rejects.toMatchObject({ status: 401 })

    expect(first(seen).authorization).toBeNull()
    expect(refresh).not.toHaveBeenCalled()
  })

  it('sends the client token when signedIn', async () => {
    const seen = record('get', '/page', { published: true })

    await getStorePage(client, { signedIn: true })

    expect(first(seen).authorization).toBe('Bearer client-1')
  })

  it('refreshes once on a 401 when signedIn', async () => {
    let token = 'old'
    const refreshing = vi.fn(async () => {
      token = 'new'
      return true
    })
    const signed = createHttpClient({ baseUrl: base, session: { accessToken: () => token, refresh: refreshing, scope: () => 'cliente-1' } })
    const sent: (string | null)[] = []
    server.use(
      http.get(`${store}/page`, ({ request }) => {
        sent.push(request.headers.get('Authorization'))
        return request.headers.get('Authorization') === 'Bearer new' ? HttpResponse.json({ published: true }) : problem(401, 'unauthenticated')
      }),
    )

    await getStorePage(signed, { signedIn: true })

    expect(sent).toEqual(['Bearer old', 'Bearer new'])
    expect(refreshing).toHaveBeenCalledTimes(1)
  })

  it('passes the abort signal on', async () => {
    record('get', '/page', { published: true })
    const controller = new AbortController()
    controller.abort()

    await expect(getStorePage(client, { signal: controller.signal })).rejects.toBeInstanceOf(ApiError)
  })
})

describe('quoteStoreOrder', () => {
  it('posts the lines and the handover and returns the server quote', async () => {
    const seen = record('post', '/quote', quote)

    await expect(quoteStoreOrder(client, { lines: orderBody.lines, handover: 'pickup' })).resolves.toEqual(quote)
    expect(first(seen).body).toEqual({ lines: orderBody.lines, handover: 'pickup' })
    expect(first(seen).authorization).toBeNull()
  })

  it('maps an item no longer offered with its lines[i] field', async () => {
    server.use(
      http.post(`${store}/quote`, () => problem(404, 'not_on_store', { errors: [{ field: 'lines[0]', message: 'Peça não está mais disponível.' }] })),
    )

    const error = await quoteStoreOrder(client, { lines: orderBody.lines, handover: 'pickup' }).catch((caught: unknown) => caught)

    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ code: 'not_on_store', fieldIssues: [{ field: 'lines[0]' }] })
  })
})

describe('quoteStoreShipping', () => {
  const answer = {
    options: [{ id: 'me-1', name: 'Correios SEDEX', price: money(3590), days: 2, free: false }],
    carrierFailed: false,
    toAgree: false,
  }

  it('posts the lines and the CEP as digits, anonymously, and returns the options', async () => {
    const seen = record('post', '/shipping/quote', answer)

    await expect(quoteStoreShipping(client, { lines: orderBody.lines, cep: '69050000' })).resolves.toEqual(answer)

    expect(first(seen).body).toEqual({ lines: orderBody.lines, cep: '69050000' })
    expect(first(seen).authorization).toBeNull()
  })

  it('reads Retry-After of a 429', async () => {
    server.use(
      http.post(`${store}/shipping/quote`, () =>
        HttpResponse.json({ status: 429, code: 'rate_limited', title: 'Muitas consultas' }, { status: 429, headers: { 'Content-Type': 'application/problem+json', 'Retry-After': '120' } }),
      ),
    )

    await expect(quoteStoreShipping(client, { lines: orderBody.lines, cep: '69050000' })).rejects.toMatchObject({ status: 429, code: 'rate_limited', retryAfterSeconds: 120 })
  })

  it('maps a CEP the server refuses to its field issue', async () => {
    server.use(http.post(`${store}/shipping/quote`, () => problem(400, 'invalid', { errors: [{ field: 'cep', message: 'Confira o CEP: use 8 dígitos.' }] })))

    await expect(quoteStoreShipping(client, { lines: orderBody.lines, cep: '123' })).rejects.toMatchObject({ code: 'invalid', fieldIssues: [{ field: 'cep' }] })
  })
})

describe('placeStoreOrder', () => {
  const placed = { number: 'P-0231', total: money(90000), deposit: money(45000), readyBy: '2026-12-12', replayed: false, confirmationEmail: false }

  it('posts the body with the Idempotency-Key and no Authorization', async () => {
    const seen = record('post', '/orders', placed, 201)

    await expect(placeStoreOrder(client, orderBody, 'key-1')).resolves.toMatchObject({ number: 'P-0231' })

    expect(first(seen).body).toEqual(orderBody)
    expect(first(seen).key).toBe('key-1')
    expect(first(seen).authorization).toBeNull()
  })

  it('sends the same key again on a retry and reads the replay', async () => {
    const seen = record('post', '/orders', { ...placed, replayed: true }, 201)

    await placeStoreOrder(client, orderBody, 'key-1')
    const replay = await placeStoreOrder(client, orderBody, 'key-1')

    expect(seen.map((call) => call.key)).toEqual(['key-1', 'key-1'])
    expect(replay.replayed).toBe(true)
    expect(replay.trackingUrl).toBeUndefined()
  })

  it('carries the new quote of store_quote_changed', async () => {
    server.use(http.post(`${store}/orders`, () => problem(409, 'store_quote_changed', { quote })))

    const error = await placeStoreOrder(client, orderBody, 'key-2').catch((caught: unknown) => caught)

    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: 409, code: 'store_quote_changed', quote })
  })

  it('sends the frete option id and never a price', async () => {
    const seen = record('post', '/orders', placed, 201)

    await placeStoreOrder(client, { ...orderBody, handover: 'delivery', shippingOptionId: 'me-1' }, 'key-6')

    expect(first(seen).body).toMatchObject({ shippingOptionId: 'me-1' })
    expect(JSON.stringify(first(seen).body)).not.toContain('freight')
  })

  it.each([
    [400, 'invalid'],
    [409, 'shipping_option_gone'],
    [422, 'idempotency_key_reused'],
    [429, 'rate_limited'],
  ])('maps %i %s', async (status, code) => {
    server.use(http.post(`${store}/orders`, () => problem(status, code)))

    await expect(placeStoreOrder(client, orderBody, 'key-3')).rejects.toMatchObject({ status, code })
  })

  it('reads Retry-After of a 429', async () => {
    server.use(
      http.post(`${store}/orders`, () =>
        HttpResponse.json({ status: 429, code: 'rate_limited', title: 'Muitos pedidos' }, { status: 429, headers: { 'Content-Type': 'application/problem+json', 'Retry-After': '90' } }),
      ),
    )

    await expect(placeStoreOrder(client, orderBody, 'key-4')).rejects.toMatchObject({ retryAfterSeconds: 90 })
  })

  it('sends the client token when signedIn so the order is linked', async () => {
    const seen = record('post', '/orders', placed, 201)

    await placeStoreOrder(client, orderBody, 'key-5', { signedIn: true })

    expect(first(seen).authorization).toBe('Bearer client-1')
  })
})

describe('tracking and claim', () => {
  const tracking = { order: { number: 'P-0231' } }

  it('reads tracking by token, anonymously, escaping the token', async () => {
    const seen = record('get', '/track/ab%2Fc', tracking)

    await expect(getStoreTracking(client, 'ab/c')).resolves.toEqual(tracking)
    expect(first(seen).authorization).toBeNull()
  })

  it('maps a wrong token to tracking_not_found', async () => {
    server.use(http.get(`${store}/track/nope`, () => problem(404, 'tracking_not_found')))

    await expect(getStoreTracking(client, 'nope')).rejects.toMatchObject({ status: 404, code: 'tracking_not_found' })
  })

  it('claims with the client token and an empty JSON body', async () => {
    const seen = record('post', '/track/tok/claim', { result: 'claimed' })

    await expect(claimStoreOrder(client, 'tok')).resolves.toEqual({ result: 'claimed' })
    expect(first(seen).body).toEqual({})
    expect(first(seen).authorization).toBe('Bearer client-1')
  })

  it.each([
    [409, 'claimed_by_other'],
    [401, 'unauthenticated'],
    [404, 'tracking_not_found'],
  ])('maps a claim refused with %i %s', async (status, code) => {
    server.use(http.post(`${store}/track/tok/claim`, () => problem(status, code)))

    await expect(claimStoreOrder(client, 'tok')).rejects.toMatchObject({ status, code })
  })
})

describe('the payment block of the tracking page', () => {
  it('reads the block anonymously, escaping the token', async () => {
    const seen = record('get', '/track/ab%2Fc/payment', { enabled: true })

    await expect(getStorePayment(client, 'ab/c')).resolves.toEqual({ enabled: true })
    expect(first(seen).authorization).toBeNull()
  })

  it('posts the payer for a Pix with no Idempotency-Key and no Authorization', async () => {
    const seen = record('post', '/track/tok/payment/pix', { chargeId: 'c1' })

    await payStoreOrderWithPix(client, 'tok', { name: 'Ana Souza', cpf: '52998224725', useOrderDocument: false, chargeId: 'c1' })

    expect(first(seen).body).toEqual({ name: 'Ana Souza', cpf: '52998224725', useOrderDocument: false, chargeId: 'c1' })
    expect(first(seen).key).toBeNull()
    expect(first(seen).authorization).toBeNull()
  })

  it('posts the payer and the installments for a card', async () => {
    const seen = record('post', '/track/tok/payment/card', { invoiceUrl: 'https://asaas.test/i/1' })

    await expect(payStoreOrderWithCard(client, 'tok', { name: 'Ana Souza', cpf: '52998224725', useOrderDocument: false, installments: 3 })).resolves.toEqual({
      invoiceUrl: 'https://asaas.test/i/1',
    })
    expect(first(seen).body).toEqual({ name: 'Ana Souza', cpf: '52998224725', useOrderDocument: false, installments: 3 })
  })

  it('posts an empty body to check', async () => {
    const seen = record('post', '/track/tok/payment/check', { recorded: false, seen: false, throttled: false })

    await expect(checkStorePayment(client, 'tok')).resolves.toEqual({ recorded: false, seen: false, throttled: false })
    expect(first(seen).body).toEqual({})
  })

  it('reads Retry-After of a 429 and the code of a provider that did not answer', async () => {
    server.use(
      http.post(`${store}/track/tok/payment/check`, () =>
        HttpResponse.json({ status: 429, code: 'rate_limited', title: 'Muitas tentativas' }, { status: 429, headers: { 'Content-Type': 'application/problem+json', 'Retry-After': '30' } }),
      ),
      http.post(`${store}/track/tok/payment/pix`, () => problem(503, 'provider_unavailable')),
    )

    await expect(checkStorePayment(client, 'tok')).rejects.toMatchObject({ status: 429, retryAfterSeconds: 30 })
    await expect(payStoreOrderWithPix(client, 'tok', { name: 'Ana Souza', cpf: '1', useOrderDocument: false })).rejects.toMatchObject({ status: 503, code: 'provider_unavailable' })
  })
})
