import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { createHttpClient } from './http'
import { getMyMembership, type MyMembership, setStoreOrderNotices } from './membership'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const mine: MyMembership = {
  storeId: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d00',
  storeName: 'Alta RPM',
  role: 'owner',
  notifyStoreOrders: true,
  version: 4,
}

describe('Minha conta', () => {
  it("reads the caller's own membership with the bearer", async () => {
    let authorization: string | null = null
    server.use(
      http.get(`${base}/api/v1/admin/membership`, ({ request }) => {
        authorization = request.headers.get('Authorization')
        return HttpResponse.json(mine)
      }),
    )

    await expect(getMyMembership(client)).resolves.toEqual(mine)
    expect(authorization).toBe('Bearer access-1')
  })

  it('sets the switch with PUT, the answer and the version', async () => {
    let body: unknown
    server.use(
      http.put(`${base}/api/v1/admin/membership/notifications`, async ({ request }) => {
        body = await request.json()
        return HttpResponse.json({ ...mine, notifyStoreOrders: false, version: 5 })
      }),
    )

    await expect(setStoreOrderNotices(client, { storeOrders: false, version: 4 })).resolves.toMatchObject({ notifyStoreOrders: false, version: 5 })
    expect(body).toEqual({ storeOrders: false, version: 4 })
  })

  it('maps a stale version to version_conflict', async () => {
    server.use(
      http.put(`${base}/api/v1/admin/membership/notifications`, () =>
        HttpResponse.json({ status: 409, code: 'version_conflict', title: 'Conflito' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } }),
      ),
    )

    await expect(setStoreOrderNotices(client, { storeOrders: true, version: 1 })).rejects.toMatchObject({ status: 409, code: 'version_conflict' })
  })
})
