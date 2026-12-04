import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import {
  changeAdBudget,
  chooseMetaAssets,
  createAd,
  discardAdDraft,
  disconnectMeta,
  endAd,
  getAd,
  getAdMinimumBudget,
  getAdsSettings,
  getMetaConnection,
  listAds,
  listMetaAssets,
  pauseAd,
  type NewAdRequest,
  resumeAd,
  saveAdsSettings,
  searchMetaCities,
  startMetaConnection,
  submitAd,
} from './ads'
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

const ads = `${base}/api/v1/admin/ads`
const adId = '0190f3c4-5e1a-7b2c-8d3e-00000000a001'

const newAd: NewAdRequest = {
  name: 'Banco Scrambler',
  kind: 'traffic',
  target: { kind: 'item', id: '0190f3c4-5e1a-7b2c-8d3e-00000000b001' },
  photo: { source: 'catalog', photoId: '0190f3c4-5e1a-7b2c-8d3e-00000000c001' },
  text: 'Banco de couro para a sua moto.',
  dailyBudget: { cents: 2500, currency: 'BRL' },
  area: { cityKey: '2490299', cityName: 'Manaus', region: 'Amazonas', radiusKm: 10 },
  schedule: { start: '2026-12-10', end: '2026-12-20' },
}

describe('the minimum budget and the cities', () => {
  it('asks for the minimum with only the parts typed so far, and for the plan with all of them', async () => {
    const urls: string[] = []
    server.use(
      http.get(`${base}/api/v1/admin/ads/meta/minimum-budget`, ({ request }) => {
        urls.push(new URL(request.url).search)
        return HttpResponse.json({ minimum: { cents: 600, currency: 'BRL' } })
      }),
    )

    await getAdMinimumBudget(client)
    await getAdMinimumBudget(client, { daily: 2500, start: '2026-12-10', end: '2026-12-20' })

    expect(urls).toEqual(['', '?daily=2500&start=2026-12-10&end=2026-12-20'])
  })

  it('searches cities by the typed start, or answers the store\'s own city without it', async () => {
    const urls: string[] = []
    server.use(
      http.get(`${base}/api/v1/admin/ads/meta/cities`, ({ request }) => {
        urls.push(new URL(request.url).search)
        return HttpResponse.json({ items: [{ key: '2490299', name: 'Manaus', region: 'Amazonas' }] })
      }),
    )

    await expect(searchMetaCities(client, 'man')).resolves.toEqual({ items: [{ key: '2490299', name: 'Manaus', region: 'Amazonas' }] })
    await searchMetaCities(client)

    expect(urls).toEqual(['?q=man', ''])
  })
})

describe('the ads', () => {
  it('lists with the cursor and the status, leaving unset filters out', async () => {
    const urls: string[] = []
    server.use(
      http.get(ads, ({ request }) => {
        urls.push(new URL(request.url).search)
        return HttpResponse.json({ items: [] })
      }),
    )

    await listAds(client)
    await listAds(client, { status: 'in_review', cursor: 'next-1', limit: 20 })

    expect(urls).toEqual(['', '?cursor=next-1&limit=20&status=in_review'])
  })

  it('creates with the Idempotency-Key it was given, and a replay sends the same key', async () => {
    const seen: { key: string | null; body: unknown }[] = []
    server.use(
      http.post(ads, async ({ request }) => {
        seen.push({ key: request.headers.get('Idempotency-Key'), body: await request.json() })
        return HttpResponse.json({ id: adId, status: 'in_review' }, { status: 201 })
      }),
    )

    await createAd(client, newAd, 'key-1')
    await createAd(client, newAd, 'key-1')

    expect(seen).toEqual([
      { key: 'key-1', body: newAd },
      { key: 'key-1', body: newAd },
    ])
  })

  it('reads one ad for the last 30 days, or for the period asked', async () => {
    const urls: string[] = []
    server.use(
      http.get(`${ads}/${adId}`, ({ request }) => {
        urls.push(new URL(request.url).search)
        return HttpResponse.json({ id: adId })
      }),
    )

    await getAd(client, adId)
    await getAd(client, adId, { from: '2026-11-01', to: '2026-11-30' })

    expect(urls).toEqual(['', '?from=2026-11-01&to=2026-11-30'])
  })

  it('sends the version read with every action, and the new budget with it', async () => {
    const seen: { method: string; path: string; body: unknown }[] = []
    const answer = async ({ request }: { request: Request }) => {
      seen.push({ method: request.method, path: new URL(request.url).pathname.replace(`/api/v1/admin/ads/${adId}`, ''), body: await request.json() })
      return HttpResponse.json({ id: adId })
    }
    server.use(
      http.post(`${ads}/${adId}/submit`, answer),
      http.post(`${ads}/${adId}/pause`, answer),
      http.post(`${ads}/${adId}/resume`, answer),
      http.post(`${ads}/${adId}/end`, answer),
      http.put(`${ads}/${adId}/budget`, answer),
      http.post(`${ads}/${adId}/discard`, async ({ request }) => {
        seen.push({ method: request.method, path: '/discard', body: await request.json() })
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await submitAd(client, adId, 1)
    await pauseAd(client, adId, 2)
    await resumeAd(client, adId, 3)
    await endAd(client, adId, 4)
    await changeAdBudget(client, adId, { cents: 3000, currency: 'BRL' }, 5)
    await expect(discardAdDraft(client, adId, 6)).resolves.toBeUndefined()

    expect(seen).toEqual([
      { method: 'POST', path: '/submit', body: { version: 1 } },
      { method: 'POST', path: '/pause', body: { version: 2 } },
      { method: 'POST', path: '/resume', body: { version: 3 } },
      { method: 'POST', path: '/end', body: { version: 4 } },
      { method: 'PUT', path: '/budget', body: { dailyBudget: { cents: 3000, currency: 'BRL' }, version: 5 } },
      { method: 'POST', path: '/discard', body: { version: 6 } },
    ])
  })

  it('throws the budget limit with the instant it lifts, and an invalid transition by code', async () => {
    server.use(
      http.put(`${ads}/${adId}/budget`, () => problem(409, 'budget_change_limit', { retryAt: '2026-12-04T17:40:00Z' })),
      http.post(`${ads}/${adId}/pause`, () => problem(409, 'invalid_transition')),
    )

    await expect(changeAdBudget(client, adId, { cents: 3000, currency: 'BRL' }, 5)).rejects.toMatchObject({ status: 409, code: 'budget_change_limit', retryAt: '2026-12-04T17:40:00Z' })
    await expect(pauseAd(client, adId, 2)).rejects.toMatchObject({ status: 409, code: 'invalid_transition' })
  })

  it('names the draft a refused create kept', async () => {
    server.use(http.post(ads, () => problem(422, 'provider_refused', { references: [{ id: adId, name: 'Banco Scrambler' }] })))

    const failure = (await createAd(client, newAd, 'key-2').catch((error: unknown) => error)) as ApiError
    expect(failure.code).toBe('provider_refused')
    expect(failure.references).toEqual([{ id: adId, name: 'Banco Scrambler' }])
  })
})

describe('the privacy settings of the ads', () => {
  it('reads them and saves the store\'s own link with the version, or null to remove it', async () => {
    const bodies: unknown[] = []
    const settings = { privacyPageUrl: 'https://altarpm.encomendo.com.br/privacidade', formPrivacyUrl: 'https://altarpm.encomendo.com.br/privacidade', privacyPageNeedsWhatsapp: false, version: 0 }
    server.use(
      http.get(`${base}/api/v1/admin/ads/settings`, () => HttpResponse.json(settings)),
      http.put(`${base}/api/v1/admin/ads/settings`, async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json({ ...settings, version: 1 })
      }),
    )

    await expect(getAdsSettings(client)).resolves.toEqual(settings)
    await expect(saveAdsSettings(client, { privacyUrl: 'https://alta.example/privacidade', version: 0 })).resolves.toMatchObject({ version: 1 })
    await saveAdsSettings(client, { privacyUrl: null, version: 1 })

    expect(bodies).toEqual([
      { privacyUrl: 'https://alta.example/privacidade', version: 0 },
      { privacyUrl: null, version: 1 },
    ])
  })

  it('maps a link that is not https to a field issue and a stale version to a conflict', async () => {
    server.use(
      http.put(`${base}/api/v1/admin/ads/settings`, () =>
        problem(400, 'invalid', { errors: [{ field: 'privacyUrl', message: 'Use um link que comece com https://.' }] }),
      ),
    )
    await expect(saveAdsSettings(client, { privacyUrl: 'http://x', version: 0 })).rejects.toMatchObject({ status: 400, fieldIssues: [{ field: 'privacyUrl' }] })

    server.use(http.put(`${base}/api/v1/admin/ads/settings`, () => problem(409, 'version_conflict')))
    await expect(saveAdsSettings(client, { privacyUrl: null, version: 0 })).rejects.toMatchObject({ status: 409, code: 'version_conflict' })
  })
})
