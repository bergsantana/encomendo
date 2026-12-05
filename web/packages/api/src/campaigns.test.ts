import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import {
  cancelCampaign,
  completeWhatsAppSignup,
  createCampaign,
  createMessageTemplate,
  deleteCampaignDraft,
  deleteMessageTemplate,
  disconnectWhatsApp,
  getCampaign,
  getCustomerNewsConsent,
  getLeadNewsConsent,
  getWhatsAppAccount,
  listCampaigns,
  listMessageTemplates,
  previewCampaignAudience,
  sendCampaign,
  setCustomerNewsConsent,
  setLeadNewsConsent,
  startWhatsAppSignup,
  updateCampaign,
} from './campaigns'
import { createHttpClient } from './http'

const base = 'http://api.test'
const campaignId = '0190f3c4-5e1a-7b2c-8d3e-000000000001'
const templateId = '0190f3c4-5e1a-7b2c-8d3e-000000000002'
const customerId = '0190f3c4-5e1a-7b2c-8d3e-000000000003'
const leadId = '0190f3c4-5e1a-7b2c-8d3e-000000000004'
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

function problem(status: number, code: string, extra: Record<string, unknown> = {}): Response {
  return HttpResponse.json({ status, code, title: 'Problema', ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

const audience = { kind: 'recent_customers', days: 90 } as const
const money = (cents: number) => ({ cents, currency: 'BRL' })
const preview = { inAudience: 12, skippedRecent: 1, skippedNoName: 0, recipients: 11, costPerMessage: money(32), estimatedCost: money(352), messagingLimit: 250, sendingDays: 1 }
const campaign = { id: campaignId, name: 'Verão', status: 'draft', audience, version: 2 }

describe('the WhatsApp account', () => {
  it('starts the signup with an empty body and reads the account', async () => {
    let sent: unknown = null
    server.use(
      http.post(`${base}/api/v1/admin/campaigns/whatsapp/signup`, async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json({ appId: '123', configId: '456', apiVersion: 'v27.0', state: 's-1', sessionInfoVersion: '3' })
      }),
      http.get(`${base}/api/v1/admin/campaigns/whatsapp/account`, () => HttpResponse.json({ state: 'none', costPerMessage: money(32) })),
    )

    await expect(startWhatsAppSignup(client)).resolves.toMatchObject({ configId: '456', state: 's-1' })
    expect(sent).toEqual({})
    await expect(getWhatsAppAccount(client)).resolves.toEqual({ state: 'none', costPerMessage: money(32) })
  })

  it('completes with what Meta answered, and says when another store has the number', async () => {
    let sent: unknown = null
    server.use(
      http.post(`${base}/api/v1/admin/campaigns/whatsapp/account`, async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json({ state: 'connected', costPerMessage: money(32) })
      }),
    )
    const body = { state: 's-1', code: 'c-1', wabaId: 'w-1', phoneNumberId: 'p-1' }

    await expect(completeWhatsAppSignup(client, body)).resolves.toMatchObject({ state: 'connected' })
    expect(sent).toEqual(body)

    server.use(
      http.post(`${base}/api/v1/admin/campaigns/whatsapp/account`, () =>
        problem(400, 'invalid', { errors: [{ field: 'phoneNumberId', message: 'Este número de WhatsApp já está conectado a outra loja do Encomendo.' }] }),
      ),
    )
    await expect(completeWhatsAppSignup(client, body)).rejects.toMatchObject({ status: 400, fieldIssues: [{ field: 'phoneNumberId' }] })
  })

  it('disconnects with a delete and takes the 204', async () => {
    let called = 0
    server.use(
      http.delete(`${base}/api/v1/admin/campaigns/whatsapp/account`, () => {
        called += 1
        return new HttpResponse(null, { status: 204 })
      }),
    )

    await expect(disconnectWhatsApp(client)).resolves.toBeUndefined()
    expect(called).toBe(1)
  })

  it('is a 404 while WhatsApp campaigns are off', async () => {
    server.use(http.get(`${base}/api/v1/admin/campaigns/whatsapp/account`, () => problem(404, 'not_found')))

    await expect(getWhatsAppAccount(client)).rejects.toMatchObject({ status: 404 })
  })
})

describe('the message templates', () => {
  it('lists, creates with its Idempotency-Key and deletes', async () => {
    let key: string | null = null
    let sent: unknown = null
    server.use(
      http.get(`${base}/api/v1/admin/message-templates`, () => HttpResponse.json({ items: [{ id: templateId, name: 'Verão', status: 'pending' }] })),
      http.post(`${base}/api/v1/admin/message-templates`, async ({ request }) => {
        key = request.headers.get('Idempotency-Key')
        sent = await request.json()
        return HttpResponse.json({ id: templateId, name: 'Verão', status: 'pending' }, { status: 201 })
      }),
      http.delete(`${base}/api/v1/admin/message-templates/${templateId}`, () => new HttpResponse(null, { status: 204 })),
    )

    await expect(listMessageTemplates(client)).resolves.toMatchObject({ items: [{ id: templateId }] })
    const body = { name: 'Verão', body: 'Oi, {{1}}! Chegaram os kits de verão.', button: { label: 'Ver na loja', target: { kind: 'page' as const } } }
    await expect(createMessageTemplate(client, body, 'key-1')).resolves.toMatchObject({ status: 'pending' })
    expect(key).toBe('key-1')
    expect(sent).toEqual(body)
    await expect(deleteMessageTemplate(client, templateId)).resolves.toBeUndefined()
  })

  it('names the campaigns that hold a template in `references`', async () => {
    server.use(http.delete(`${base}/api/v1/admin/message-templates/${templateId}`, () => problem(409, 'template_in_use', { references: [{ id: campaignId, name: 'Verão' }] })))

    await expect(deleteMessageTemplate(client, templateId)).rejects.toMatchObject({ status: 409, code: 'template_in_use', references: [{ id: campaignId, name: 'Verão' }] })
  })
})

describe('the campaigns', () => {
  it('lists with only the filters given and reads the next page by its cursor', async () => {
    const urls: URL[] = []
    server.use(
      http.get(`${base}/api/v1/admin/campaigns`, ({ request }) => {
        urls.push(new URL(request.url))
        return HttpResponse.json({ items: [], nextCursor: 'c2' })
      }),
    )

    await expect(listCampaigns(client)).resolves.toEqual({ items: [], nextCursor: 'c2' })
    await listCampaigns(client, { cursor: 'c2', limit: 20, status: 'sending' })

    expect(urls[0]?.search).toBe('')
    expect(Object.fromEntries(urls[1]?.searchParams ?? [])).toEqual({ cursor: 'c2', limit: '20', status: 'sending' })
  })

  it('saves a draft, reads it and changes it with the version it read', async () => {
    const calls: [string, string, unknown][] = []
    const answer = async ({ request }: { request: Request }) => {
      calls.push([request.method, new URL(request.url).pathname, await request.json().catch(() => null)])
      return HttpResponse.json(campaign)
    }
    server.use(
      http.post(`${base}/api/v1/admin/campaigns`, answer),
      http.get(`${base}/api/v1/admin/campaigns/${campaignId}`, answer),
      http.put(`${base}/api/v1/admin/campaigns/${campaignId}`, answer),
      http.delete(`${base}/api/v1/admin/campaigns/${campaignId}`, () => new HttpResponse(null, { status: 204 })),
    )
    const body = { name: 'Verão', templateId, audience }

    await createCampaign(client, body)
    await getCampaign(client, campaignId)
    await updateCampaign(client, campaignId, { ...body, version: 2 })
    await expect(deleteCampaignDraft(client, campaignId)).resolves.toBeUndefined()

    expect(calls).toEqual([
      ['POST', '/api/v1/admin/campaigns', body],
      ['GET', `/api/v1/admin/campaigns/${campaignId}`, null],
      ['PUT', `/api/v1/admin/campaigns/${campaignId}`, { ...body, version: 2 }],
    ])
  })

  it('counts an audience on the server', async () => {
    let sent: unknown = null
    server.use(
      http.post(`${base}/api/v1/admin/campaigns/audience`, async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json(preview)
      }),
    )

    await expect(previewCampaignAudience(client, { audience, templateId })).resolves.toEqual(preview)
    expect(sent).toEqual({ audience, templateId })
  })

  it('sends with the confirmed count and its Idempotency-Key, and carries the new count of an audience_changed', async () => {
    const seen: { key: string | null; body: unknown }[] = []
    server.use(
      http.post(`${base}/api/v1/admin/campaigns/${campaignId}/send`, async ({ request }) => {
        seen.push({ key: request.headers.get('Idempotency-Key'), body: await request.json() })
        return seen.length === 1 ? problem(409, 'audience_changed', { audiencePreview: preview }) : HttpResponse.json({ ...campaign, status: 'sending' })
      }),
    )
    const body = { version: 2, expectedRecipients: 12 }

    await expect(sendCampaign(client, campaignId, body, 'key-1')).rejects.toMatchObject({ status: 409, code: 'audience_changed', audiencePreview: preview })
    await expect(sendCampaign(client, campaignId, { version: 2, expectedRecipients: 11 }, 'key-2')).resolves.toMatchObject({ status: 'sending' })

    expect(seen).toEqual([
      { key: 'key-1', body },
      { key: 'key-2', body: { version: 2, expectedRecipients: 11 } },
    ])
  })

  it('cancels with the version', async () => {
    let sent: unknown = null
    server.use(
      http.post(`${base}/api/v1/admin/campaigns/${campaignId}/cancel`, async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json({ ...campaign, status: 'cancelled' })
      }),
    )

    await expect(cancelCampaign(client, campaignId, 3)).resolves.toMatchObject({ status: 'cancelled' })
    expect(sent).toEqual({ version: 3 })
  })
})

describe('the aceite de novidades', () => {
  it('reads and changes it by customer and by Interessado, never with a phone in the address', async () => {
    const calls: [string, string, unknown][] = []
    const answer = async ({ request }: { request: Request }) => {
      calls.push([request.method, new URL(request.url).pathname, await request.json().catch(() => null)])
      return HttpResponse.json({ subscribed: request.method === 'PUT', history: [] })
    }
    server.use(
      http.get(`${base}/api/v1/admin/customers/${customerId}/whatsapp-news`, answer),
      http.put(`${base}/api/v1/admin/customers/${customerId}/whatsapp-news`, answer),
      http.get(`${base}/api/v1/admin/leads/${leadId}/whatsapp-news`, answer),
      http.put(`${base}/api/v1/admin/leads/${leadId}/whatsapp-news`, answer),
    )

    await getCustomerNewsConsent(client, customerId)
    await setCustomerNewsConsent(client, customerId, true)
    await getLeadNewsConsent(client, leadId)
    await setLeadNewsConsent(client, leadId, false)

    expect(calls).toEqual([
      ['GET', `/api/v1/admin/customers/${customerId}/whatsapp-news`, null],
      ['PUT', `/api/v1/admin/customers/${customerId}/whatsapp-news`, { subscribed: true }],
      ['GET', `/api/v1/admin/leads/${leadId}/whatsapp-news`, null],
      ['PUT', `/api/v1/admin/leads/${leadId}/whatsapp-news`, { subscribed: false }],
    ])
  })

  it('says an erased Interessado has none', async () => {
    server.use(http.get(`${base}/api/v1/admin/leads/${leadId}/whatsapp-news`, () => problem(409, 'lead_anonymized')))

    await expect(getLeadNewsConsent(client, leadId)).rejects.toMatchObject({ status: 409, code: 'lead_anonymized' })
  })
})
