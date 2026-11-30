import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { listAudit } from './audit'
import { createHttpClient } from './http'

const base = 'http://api.test'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

function record(answer: unknown): URL[] {
  const seen: URL[] = []
  server.use(
    http.get(`${base}/api/v1/admin/audit`, ({ request }) => {
      seen.push(new URL(request.url))
      return HttpResponse.json(answer as Record<string, unknown>)
    }),
  )
  return seen
}

describe('Atividade', () => {
  it('reads a page and returns it as sent', async () => {
    const page = {
      items: [
        {
          id: 'e1',
          at: '2026-11-29T17:32:00Z',
          actor: { kind: 'member', userId: 'u1', name: 'Ana' },
          action: 'changed',
          area: 'pedidos',
          subject: { kind: 'order', id: 'o1', label: 'P-0231' },
          changes: [{ row: 'update', field: 'status', label: 'Situação', kind: 'text', from: 'A comprar', to: 'Comprado' }],
        },
      ],
      nextCursor: 'c2',
    }
    const seen = record(page)

    await expect(listAudit(client)).resolves.toEqual(page)
    expect(seen[0]?.search).toBe('')
  })

  it('sends every filter, the cursor and the limit, and leaves out what is not set', async () => {
    const seen = record({ items: [] })

    await listAudit(client, { area: 'compras', actorKind: 'member', memberId: 'u1', from: '2026-11-01', to: '2026-11-29' }, { cursor: 'c1', limit: 50 })
    await listAudit(client, { actorKind: 'system' })

    expect(Object.fromEntries(seen[0]?.searchParams ?? [])).toEqual({
      area: 'compras',
      actorKind: 'member',
      memberId: 'u1',
      from: '2026-11-01',
      to: '2026-11-29',
      cursor: 'c1',
      limit: '50',
    })
    expect(Object.fromEntries(seen[1]?.searchParams ?? [])).toEqual({ actorKind: 'system' })
  })

  it.each([
    [400, 'invalid'],
    [403, 'forbidden'],
  ])('maps %i %s', async (status, code) => {
    server.use(
      http.get(`${base}/api/v1/admin/audit`, () => HttpResponse.json({ status, code, title: 'Problema' }, { status, headers: { 'Content-Type': 'application/problem+json' } })),
    )

    await expect(listAudit(client)).rejects.toMatchObject({ status, code })
  })
})
