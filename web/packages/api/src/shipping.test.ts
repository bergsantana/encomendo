import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { ApiError, createHttpClient } from './http'
import {
  addOrderTrackingCode,
  buyShippingLabel,
  cancelShippingLabel,
  disconnectMelhorEnvio,
  getPostingFee,
  getShippingConnection,
  getShippingSettings,
  listOrderShipments,
  printShippingLabel,
  quoteOrderShipping,
  removeOrderTrackingCode,
  savePostingFee,
  saveShippingRules,
  saveShippingSettings,
  sendShipmentMessage,
  startMelhorEnvioConnection,
} from './shipping'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const orderId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d01'
const shipmentId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d02'
const settings = { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, rules: [], version: 1, melhorEnvioEnabled: true, connection: { state: 'none' } }

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

describe('shipping settings', () => {
  it('reads and saves the origin, then the rules, each with the version it read', async () => {
    const seen: { method: string; path: string; body: unknown }[] = []
    server.use(
      http.all(`${base}/api/v1/admin/shipping/settings`, async ({ request }) => {
        seen.push({ method: request.method, path: new URL(request.url).pathname, body: await request.json().catch(() => null) })
        return HttpResponse.json(settings)
      }),
      http.put(`${base}/api/v1/admin/shipping/rules`, async ({ request }) => {
        seen.push({ method: request.method, path: new URL(request.url).pathname, body: await request.json() })
        return HttpResponse.json({ ...settings, version: 2 })
      }),
    )

    await expect(getShippingSettings(client)).resolves.toEqual(settings)
    await saveShippingSettings(client, { origin: null, declareValue: false, version: 1 })
    await expect(saveShippingRules(client, { rules: [{ label: 'Entrega local', region: 'all', priceCents: 1500, days: 2 }], version: 1 })).resolves.toMatchObject({ version: 2 })

    expect(seen.map((call) => `${call.method} ${call.path}`)).toEqual(['GET /api/v1/admin/shipping/settings', 'PUT /api/v1/admin/shipping/settings', 'PUT /api/v1/admin/shipping/rules'])
    expect(seen[1]?.body).toEqual({ origin: null, declareValue: false, version: 1 })
    expect(seen[2]?.body).toEqual({ rules: [{ label: 'Entrega local', region: 'all', priceCents: 1500, days: 2 }], version: 1 })
  })

  it('reads and saves "Remuneração por postagem" on its own route, with the settings\' version', async () => {
    const seen: { method: string; body: unknown }[] = []
    const fee = { postingFee: { basisPoints: 1250, fixed: { cents: 200, currency: 'BRL' } }, version: 3 }
    server.use(
      http.all(`${base}/api/v1/admin/shipping/posting-fee`, async ({ request }) => {
        seen.push({ method: request.method, body: await request.json().catch(() => null) })
        return HttpResponse.json(request.method === 'PUT' ? { ...fee, version: 4 } : fee)
      }),
    )

    await expect(getPostingFee(client)).resolves.toEqual(fee)
    await expect(savePostingFee(client, { postingFee: { basisPoints: 1250, fixedCents: 200 }, version: 3 })).resolves.toMatchObject({ version: 4 })

    expect(seen).toEqual([
      { method: 'GET', body: null },
      { method: 'PUT', body: { postingFee: { basisPoints: 1250, fixedCents: 200 }, version: 3 } },
    ])
  })

  it('names the field of a refusal the way the form needs it', async () => {
    server.use(http.put(`${base}/api/v1/admin/shipping/rules`, () => problem(400, 'invalid', { errors: [{ field: 'rules[0].cepRanges[1].from', message: 'Confira o CEP: use 8 dígitos.' }] })))

    const failure = await saveShippingRules(client, { rules: [], version: 1 }).catch((error: unknown) => error)

    expect(failure).toBeInstanceOf(ApiError)
    expect((failure as ApiError).fieldIssues).toEqual([{ field: 'rules[0].cepRanges[1].from', message: 'Confira o CEP: use 8 dígitos.' }])
  })
})

describe('the Melhor Envio connection', () => {
  it('reads the account, starts the authorization and disconnects', async () => {
    const seen: string[] = []
    server.use(
      http.get(`${base}/api/v1/admin/shipping/connection`, () => HttpResponse.json({ state: 'connected', accountEmail: 'ana@loja.com', balance: { cents: 1000, currency: 'BRL' } })),
      http.post(`${base}/api/v1/admin/shipping/melhor-envio/connect`, () => HttpResponse.json({ authorizeUrl: 'https://melhorenvio.com.br/oauth/authorize?state=abc' })),
      http.delete(`${base}/api/v1/admin/shipping/melhor-envio/connection`, ({ request }) => {
        seen.push(request.method)
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await expect(getShippingConnection(client)).resolves.toMatchObject({ state: 'connected', accountEmail: 'ana@loja.com' })
    await expect(startMelhorEnvioConnection(client)).resolves.toEqual({ authorizeUrl: 'https://melhorenvio.com.br/oauth/authorize?state=abc' })
    await disconnectMelhorEnvio(client)
    expect(seen).toEqual(['DELETE'])
  })

  it('answers 404 while the server switch is off, which the screen reads as "not available"', async () => {
    server.use(http.get(`${base}/api/v1/admin/shipping/connection`, () => problem(404, 'not_found')))

    await expect(getShippingConnection(client)).rejects.toMatchObject({ status: 404 })
  })
})

describe('quoting and the shipments of an order', () => {
  it('quotes the lines to a CEP and keeps the new options of a changed price', async () => {
    let body: unknown
    server.use(
      http.post(`${base}/api/v1/admin/orders/shipping-quote`, async ({ request }) => {
        body = await request.json()
        return HttpResponse.json({ options: [], melhorEnvio: 'not_connected', hasTable: false })
      }),
    )

    await quoteOrderShipping(client, { lines: [{ itemId: orderId, quantity: 1 }], cep: '69050000', state: 'AM' })
    expect(body).toEqual({ lines: [{ itemId: orderId, quantity: 1 }], cep: '69050000', state: 'AM' })

    const options = { options: [{ id: 'me:1', source: 'melhor_envio', serviceName: 'SEDEX', price: { cents: 3000, currency: 'BRL' }, days: 2, free: false }], melhorEnvio: 'ok', hasTable: false }
    server.use(http.post(`${base}/api/v1/admin/orders/shipping-quote`, () => problem(409, 'shipping_quote_changed', { shippingQuote: options })))
    const failure = await quoteOrderShipping(client, { lines: [], cep: '69050000' }).catch((error: unknown) => error)
    expect((failure as ApiError).shippingQuote).toEqual(options)
  })

  it('lists the shipments, types a code, removes it and asks for the WhatsApp link', async () => {
    const seen: string[] = []
    server.use(
      http.get(`${base}/api/v1/admin/orders/${orderId}/shipments`, () => HttpResponse.json({ shipments: [], connection: 'connected' })),
      http.post(`${base}/api/v1/admin/orders/${orderId}/shipments`, async ({ request }) => {
        seen.push(`POST ${JSON.stringify(await request.json())}`)
        return HttpResponse.json({ order: {}, shipment: {} }, { status: 201 })
      }),
      http.delete(`${base}/api/v1/admin/orders/${orderId}/shipments/${shipmentId}`, () => new HttpResponse(null, { status: 204 })),
      http.post(`${base}/api/v1/admin/orders/${orderId}/shipments/${shipmentId}/whatsapp`, () => HttpResponse.json({ whatsappUrl: 'https://wa.me/5592991234567?text=ok' })),
    )

    await expect(listOrderShipments(client, orderId)).resolves.toEqual({ shipments: [], connection: 'connected' })
    await addOrderTrackingCode(client, orderId, { tracking: { carrier: 'correios', trackingCode: 'AA123456789BR' }, version: 3 })
    await removeOrderTrackingCode(client, orderId, shipmentId)
    await expect(sendShipmentMessage(client, orderId, shipmentId)).resolves.toEqual({ whatsappUrl: 'https://wa.me/5592991234567?text=ok' })
    expect(seen).toEqual(['POST {"tracking":{"carrier":"correios","trackingCode":"AA123456789BR"},"version":3}'])
  })

  it('buys a label with the idempotency key, prints it and cancels it', async () => {
    let key: string | null = null
    let body: unknown
    server.use(
      http.post(`${base}/api/v1/admin/orders/${orderId}/shipments/label`, async ({ request }) => {
        key = request.headers.get('Idempotency-Key')
        body = await request.json()
        return HttpResponse.json({ shipments: [] }, { status: 201 })
      }),
      http.post(`${base}/api/v1/admin/orders/${orderId}/shipments/${shipmentId}/print`, () => HttpResponse.json({ url: 'https://melhorenvio.com.br/imprimir/1' })),
      http.post(`${base}/api/v1/admin/orders/${orderId}/shipments/${shipmentId}/cancel`, () => HttpResponse.json({ id: shipmentId, state: 'cancelled' })),
    )

    await buyShippingLabel(client, orderId, { recipientDocument: '52998224725', invoiceKey: '1'.repeat(44) }, 'key-1')
    expect(key).toBe('key-1')
    expect(body).toEqual({ recipientDocument: '52998224725', invoiceKey: '1'.repeat(44) })
    await expect(printShippingLabel(client, orderId, shipmentId)).resolves.toEqual({ url: 'https://melhorenvio.com.br/imprimir/1' })
    await expect(cancelShippingLabel(client, orderId, shipmentId)).resolves.toMatchObject({ state: 'cancelled' })
  })

  it('throws the problem code of a balance that is too low, for the dialog to word', async () => {
    server.use(http.post(`${base}/api/v1/admin/orders/${orderId}/shipments/label`, () => problem(409, 'shipping_balance')))

    await expect(buyShippingLabel(client, orderId, {}, 'key-2')).rejects.toMatchObject({ status: 409, code: 'shipping_balance' })
  })
})
