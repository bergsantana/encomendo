import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { createHttpClient } from './http'
import { addLeadNote, anonymizeLead, createLead, getLead, getLeadsToday, listLeads, moveLead, updateLead } from './leads'

const base = 'http://api.test'
const leadId = '0190f3c4-5e1a-7b2c-8d3e-000000000001'
const adId = '0190f3c4-5e1a-7b2c-8d3e-000000000002'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

const lead = { id: leadId, status: 'new', anonymized: false, source: { kind: 'staff' }, entries: [], entriesTruncated: false, lastActivityAt: '2026-12-04T15:00:00Z', createdAt: '2026-12-04T15:00:00Z', version: 1 }

describe('Interessados', () => {
  it('lists with only the filters that were given, and reads the next page by its cursor', async () => {
    const urls: URL[] = []
    server.use(
      http.get(`${base}/api/v1/admin/leads`, ({ request }) => {
        urls.push(new URL(request.url))
        return HttpResponse.json({ items: [], nextCursor: 'c2' })
      }),
    )

    await expect(listLeads(client)).resolves.toEqual({ items: [], nextCursor: 'c2' })
    await listLeads(client, { cursor: 'c2', limit: 20, status: 'talking', q: 'ana', adId })

    expect(urls[0]?.search).toBe('')
    expect(Object.fromEntries(urls[1]?.searchParams ?? [])).toEqual({ cursor: 'c2', limit: '20', status: 'talking', q: 'ana', adId })
  })

  it('creates one and names the existing Interessado when the WhatsApp is taken', async () => {
    let sent: unknown = null
    server.use(
      http.post(`${base}/api/v1/admin/leads`, async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json(lead, { status: 201 })
      }),
    )
    await expect(createLead(client, { name: 'Ana', phone: '(92) 99123-4567' })).resolves.toMatchObject({ id: leadId })
    expect(sent).toEqual({ name: 'Ana', phone: '(92) 99123-4567' })

    server.use(http.post(`${base}/api/v1/admin/leads`, () => problem(409, 'phone_taken', { references: [{ id: leadId, name: 'Ana Souza' }] })))
    await expect(createLead(client, { name: 'Ana', phone: '92991234567' })).rejects.toMatchObject({ status: 409, code: 'phone_taken', references: [{ id: leadId, name: 'Ana Souza' }] })
  })

  it('reads Hoje\'s count and one Interessado', async () => {
    server.use(
      http.get(`${base}/api/v1/admin/leads/today`, () => HttpResponse.json({ newCount: 3 })),
      http.get(`${base}/api/v1/admin/leads/${leadId}`, () => HttpResponse.json(lead)),
    )

    await expect(getLeadsToday(client)).resolves.toEqual({ newCount: 3 })
    await expect(getLead(client, leadId)).resolves.toMatchObject({ id: leadId })
  })

  it('corrects the data, moves the status and adds a note, each on its own address', async () => {
    const calls: [string, string, unknown][] = []
    const answer = async ({ request }: { request: Request }) => {
      calls.push([request.method, new URL(request.url).pathname, await request.json()])
      return HttpResponse.json(lead)
    }
    server.use(
      http.put(`${base}/api/v1/admin/leads/${leadId}`, answer),
      http.post(`${base}/api/v1/admin/leads/${leadId}/status`, answer),
      http.post(`${base}/api/v1/admin/leads/${leadId}/notes`, answer),
      http.post(`${base}/api/v1/admin/leads/${leadId}/anonymize`, answer),
    )

    await updateLead(client, leadId, { name: 'Ana', email: null, version: 1 })
    await moveLead(client, leadId, { status: 'talking', version: 2 })
    await addLeadNote(client, leadId, { text: 'Pediu orçamento.' })
    await anonymizeLead(client, leadId, 3)

    expect(calls).toEqual([
      ['PUT', `/api/v1/admin/leads/${leadId}`, { name: 'Ana', email: null, version: 1 }],
      ['POST', `/api/v1/admin/leads/${leadId}/status`, { status: 'talking', version: 2 }],
      ['POST', `/api/v1/admin/leads/${leadId}/notes`, { text: 'Pediu orçamento.' }],
      ['POST', `/api/v1/admin/leads/${leadId}/anonymize`, { version: 3 }],
    ])
  })

  it.each(['version_conflict', 'invalid_transition', 'lead_anonymized'])('maps the refusal %s', async (code) => {
    server.use(http.post(`${base}/api/v1/admin/leads/${leadId}/status`, () => problem(409, code)))

    await expect(moveLead(client, leadId, { status: 'lost', version: 1 })).rejects.toMatchObject({ status: 409, code })
  })

  it('maps a field error and a wrong address', async () => {
    server.use(http.post(`${base}/api/v1/admin/leads/${leadId}/notes`, () => problem(400, 'invalid', { errors: [{ field: 'text', message: 'Escreva a observação.' }] })))
    await expect(addLeadNote(client, leadId, { text: '' })).rejects.toMatchObject({ status: 400, fieldIssues: [{ field: 'text', message: 'Escreva a observação.' }] })

    server.use(http.get(`${base}/api/v1/admin/leads/${leadId}`, () => problem(404, 'not_found')))
    await expect(getLead(client, leadId)).rejects.toMatchObject({ status: 404 })
  })
})
