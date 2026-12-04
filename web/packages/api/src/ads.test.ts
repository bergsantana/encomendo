import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { chooseMetaAssets, disconnectMeta, getMetaConnection, listMetaAssets, startMetaConnection } from './ads'
import { type ApiError, createHttpClient } from './http'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

const assets = {
  pages: [{ id: '1001', name: 'Alta RPM' }],
  adAccounts: [{ id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' }],
  datasets: [{ id: '9001', name: 'Dataset Alta RPM' }],
}

describe('the Meta connection', () => {
  it('reads the connection and starts the authorization with an empty body', async () => {
    let started: unknown = null
    server.use(
      http.get(`${base}/api/v1/admin/ads/meta/connection`, () => HttpResponse.json({ state: 'choosing' })),
      http.post(`${base}/api/v1/admin/ads/meta/connect`, async ({ request }) => {
        started = await request.json()
        return HttpResponse.json({ url: 'https://www.facebook.com/dialog/oauth?state=abc' })
      }),
    )

    await expect(getMetaConnection(client)).resolves.toEqual({ state: 'choosing' })
    await expect(startMetaConnection(client)).resolves.toEqual({ url: 'https://www.facebook.com/dialog/oauth?state=abc' })
    expect(started).toEqual({})
  })

  it('lists the assets, saves the choice and disconnects', async () => {
    const seen: { method: string; body: unknown }[] = []
    server.use(
      http.get(`${base}/api/v1/admin/ads/meta/assets`, () => HttpResponse.json(assets)),
      http.put(`${base}/api/v1/admin/ads/meta/connection`, async ({ request }) => {
        seen.push({ method: request.method, body: await request.json() })
        return HttpResponse.json({ state: 'connected', page: assets.pages[0], adAccount: assets.adAccounts[0], dataset: assets.datasets[0] })
      }),
      http.delete(`${base}/api/v1/admin/ads/meta/connection`, ({ request }) => {
        seen.push({ method: request.method, body: null })
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await expect(listMetaAssets(client)).resolves.toEqual(assets)
    await expect(chooseMetaAssets(client, { pageId: '1001', adAccountId: 'act_55', datasetId: '9001' })).resolves.toMatchObject({ state: 'connected' })
    await disconnectMeta(client)

    expect(seen).toEqual([
      { method: 'PUT', body: { pageId: '1001', adAccountId: 'act_55', datasetId: '9001' } },
      { method: 'DELETE', body: null },
    ])
  })

  it('names the field of a refusal and the codes of a conflict and an outage', async () => {
    server.use(
      http.put(`${base}/api/v1/admin/ads/meta/connection`, () => problem(400, 'invalid', { errors: [{ field: 'adAccountId', message: 'A conta de anúncios precisa estar em reais (BRL).' }] })),
      http.get(`${base}/api/v1/admin/ads/meta/assets`, () => problem(409, 'meta_not_connected')),
      http.get(`${base}/api/v1/admin/ads/meta/connection`, () => problem(404, 'not_found')),
    )

    const invalid = await chooseMetaAssets(client, { pageId: '1', adAccountId: 'act_1', datasetId: '2' }).catch((error: unknown) => error)
    expect((invalid as ApiError).fieldIssues).toEqual([{ field: 'adAccountId', message: 'A conta de anúncios precisa estar em reais (BRL).' }])
    await expect(listMetaAssets(client)).rejects.toMatchObject({ status: 409, code: 'meta_not_connected' })
    await expect(getMetaConnection(client)).rejects.toMatchObject({ status: 404 })
  })
})
