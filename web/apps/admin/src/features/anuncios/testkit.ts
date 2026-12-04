import type { Ad, AdSummary, MetaConnection, Permission, Storefront } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { altaRpm, authSession } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { settings } from '../catalogo/testkit'
import { connectedMeta } from '../settings/ads/testkit'

// Fixtures the Anúncios specs share: what GET …/ads and GET …/ads/{adId}
// answer, written out as the API would send them, so a test can tell a screen
// that shows an answer from one that works it out.

export const brl = (cents: number) => ({ cents, currency: 'BRL' })
export const adId = '0190f3c4-5e1a-7b2c-8d3e-00000000a001'
export const itemId = '0190f3c4-5e1a-7b2c-8d3e-000000000101'
export const kitId = '0190f3c4-5e1a-7b2c-8d3e-000000000201'
export const photoId = '0190f3c4-5e1a-7b2c-8d3e-00000000c001'
export const secondPhotoId = '0190f3c4-5e1a-7b2c-8d3e-00000000c002'

/** The roles' permissions as far as Anúncios goes (ADR 0043): the Dono connects and manages, the Admin manages, the others read. */
export const owner: Permission[] = ['order:read', 'settings:read', 'settings:write', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage', 'ads:connect']
export const admin: Permission[] = ['order:read', 'settings:read', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage']
export const staff: Permission[] = ['order:read', 'catalog:read', 'ads:read']

/** problem answers like the API does when it refuses a call, with the extra fields some refusals carry. */
export function problem(status: number, code: string, title: string, extra: Record<string, unknown> = {}) {
  return HttpResponse.json({ type: 'about:blank', title, status, code, ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

/** summary is one row of the list: a visit ad for an item, active, with its spend and clicks. */
export function summary(overrides: Partial<AdSummary> = {}): AdSummary {
  return {
    id: adId,
    name: 'Banco Scrambler',
    kind: 'traffic',
    target: { kind: 'item', id: itemId, name: 'Banco de couro Scrambler' },
    status: 'active',
    dailyBudget: brl(2500),
    schedule: { start: '2026-12-01', end: '2026-12-20' },
    spendToday: brl(1830),
    spendTotal: brl(9450),
    keyResult: { metric: 'clicks', count: 1234 },
    orders: 0,
    ordersValue: brl(0),
    resultsUpdatedAt: '2026-12-04T15:00:00Z',
    createdAt: '2026-11-30T12:00:00Z',
    version: 3,
    ...overrides,
  }
}

/** ad is the whole ad of `summary`, with a week of results; the days are Meta's, and the totals are what the API sent. */
export function ad(overrides: Partial<Ad> = {}): Ad {
  return {
    id: adId,
    name: 'Banco Scrambler',
    kind: 'traffic',
    target: { kind: 'item', id: itemId, name: 'Banco de couro Scrambler' },
    status: 'active',
    photo: { source: 'catalog', photoId, url: 'https://files.test/foto-1.jpg', expiresAt: '2026-12-04T18:00:00Z' },
    text: 'Banco de couro feito sob medida.\nChega em 15 dias.',
    headline: 'Banco Scrambler',
    dailyBudget: brl(2500),
    area: { cityKey: '2490299', cityName: 'Manaus', region: 'Amazonas', radiusKm: 10 },
    schedule: { start: '2026-12-01', end: '2026-12-20' },
    plan: { days: 20, total: brl(50000) },
    spendToday: brl(1830),
    spendTotal: brl(9450),
    keyResult: { metric: 'clicks', count: 1234 },
    totals: { spend: brl(9450), reach: 5400, impressions: 12000, clicks: 1234, conversations: 0, leads: 0, orders: 0, ordersValue: brl(0) },
    results: {
      from: '2026-11-05',
      to: '2026-12-04',
      days: [
        { day: '2026-12-02', spend: brl(2500), reach: 900, impressions: 2100, clicks: 210, conversations: 0, leads: 0 },
        { day: '2026-12-03', spend: brl(2400), reach: 950, impressions: 2000, clicks: 190, conversations: 0, leads: 0 },
      ],
      totals: { spend: brl(4900), impressions: 4100, clicks: 400, conversations: 0, leads: 0, orders: 0, ordersValue: brl(0) },
    },
    resultsUpdatedAt: '2026-12-04T15:00:00Z',
    budgetChangesLeft: 4,
    createdBy: { id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d9e', name: 'Ana Souza' },
    createdAt: '2026-11-30T12:00:00Z',
    updatedAt: '2026-12-04T15:00:00Z',
    version: 3,
    ...overrides,
  }
}

/** storefront is the store page's settings as far as "Novo anúncio" reads them: on the air, with a cover. */
export function storefront(overrides: Partial<Storefront> = {}): Storefront {
  return { published: true, cover: { url: 'https://files.test/capa.jpg', expiresAt: '2026-12-04T18:00:00Z' }, ...overrides } as Storefront
}

/** shell answers what every Anúncios screen reads around its own data: the session, the store's settings (in Manaus, an hour behind São Paulo's clock), Hoje, and the Meta connection. */
export function shell(permissions: Permission[], options: { role?: 'owner' | 'admin' | 'staff'; connection?: MetaConnection | Response } = {}) {
  const connection = options.connection ?? connectedMeta
  return [
    todayHandler(),
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: options.role ?? 'owner', permissions, memberships: [{ tenant: altaRpm, role: options.role ?? 'owner', status: 'active' }] }))),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings({ timeZone: 'America/Manaus' }))),
    // A refusal is cloned: the menu and the screen both read the connection, and a Response body is read once.
    http.get('*/api/v1/admin/ads/meta/connection', () => (connection instanceof Response ? connection.clone() : HttpResponse.json(connection))),
  ]
}
