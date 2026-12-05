import type { AudiencePreview, Campaign, CampaignSummary, MessageTemplate, NewsConsentState, Permission, WhatsAppAccount } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { shell as adsShell } from '../anuncios/testkit'

export { admin, brl, owner, problem, staff } from '../anuncios/testkit'

// Fixtures the Campanhas de WhatsApp specs share (ADR 0043, phase 5): what the
// campaigns routes answer, written out as the API would send them, so a test can
// tell a screen that shows an answer from one that works it out.

const money = (cents: number) => ({ cents, currency: 'BRL' })

export const templateId = '0190f3c4-5e1a-7b2c-8d3e-00000000d001'
export const pausedTemplateId = '0190f3c4-5e1a-7b2c-8d3e-00000000d002'
export const campaignId = '0190f3c4-5e1a-7b2c-8d3e-00000000e001'
export const secondCampaignId = '0190f3c4-5e1a-7b2c-8d3e-00000000e002'
const ana = { id: '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d9e', name: 'Ana Souza' }

/** account is a connected WhatsApp account of the store. */
export function account(overrides: Partial<WhatsAppAccount> = {}): WhatsAppAccount {
  return {
    state: 'connected',
    phone: '5592991234567',
    displayName: 'Alta RPM',
    nameStatus: 'approved',
    quality: 'high',
    messagingLimit: 250,
    billingReady: true,
    coexistence: true,
    costPerMessage: money(32),
    connectedAt: '2026-12-04T12:00:00Z',
    checkedAt: '2026-12-04T15:00:00Z',
    ...overrides,
  }
}

/** template is an approved template with a button, made in the account now connected. */
export function template(overrides: Partial<MessageTemplate> = {}): MessageTemplate {
  return {
    id: templateId,
    name: 'Kits de verão',
    metaName: 'kits_de_verao_d001',
    body: 'Oi, {{1}}! Chegaram os kits de verão.',
    footer: 'Para não receber mais, responda Parar.',
    preview: 'Oi, Maria! Chegaram os kits de verão.',
    usesName: true,
    button: { label: 'Ver na loja', target: { kind: 'page' }, url: 'https://altarpm.encomendo.com.br/' },
    status: 'approved',
    otherAccount: false,
    createdBy: ana,
    createdAt: '2026-12-03T12:00:00Z',
    updatedAt: '2026-12-03T15:00:00Z',
    ...overrides,
  }
}

/** preview is the server's count for 12 people with an aceite, one of them resting. */
export function preview(overrides: Partial<AudiencePreview> = {}): AudiencePreview {
  return { inAudience: 12, skippedRecent: 1, skippedNoName: 0, recipients: 11, costPerMessage: money(32), estimatedCost: money(352), messagingLimit: 250, sendingDays: 1, ...overrides }
}

const templateRef = { id: templateId, name: 'Kits de verão', status: 'approved', preview: 'Oi, Maria! Chegaram os kits de verão.' } as const

/** summary is one row of the list: a draft for the recent customers. */
export function summary(overrides: Partial<CampaignSummary> = {}): CampaignSummary {
  return { id: campaignId, name: 'Verão', status: 'draft', template: templateRef, audience: { kind: 'recent_customers', days: 90 }, createdAt: '2026-12-04T12:00:00Z', version: 1, ...overrides }
}

/** results are the counts of a campaign that started: 11 people, 8 delivered, 5 read, 1 failed, 1 stop. */
export const results: NonNullable<Campaign['results']> = {
  recipients: 11,
  skippedRecent: 1,
  skippedNoName: 2,
  waiting: 2,
  sent: 9,
  delivered: 8,
  read: 5,
  failed: 1,
  notSent: 0,
  stops: 1,
  costPerMessage: money(32),
  estimatedCost: money(256),
  failures: { notOnWhatsapp: 1, stoppedOffers: 0, metaLimit: 0, other: 0 },
  updatedAt: '2026-12-04T15:30:00Z',
}

/** campaign is a draft with its count; a started one passes `status` and `results`. */
export function campaign(overrides: Partial<Campaign> = {}): Campaign {
  return {
    id: campaignId,
    name: 'Verão',
    status: 'draft',
    template: templateRef,
    audience: { kind: 'recent_customers', days: 90 },
    preview: preview(),
    createdBy: ana,
    createdAt: '2026-12-04T12:00:00Z',
    version: 1,
    ...overrides,
  }
}

/** consent is "Novidades pelo WhatsApp" of a person who receives them, from the store page's Finalizar. */
export function consent(overrides: Partial<NewsConsentState> = {}): NewsConsentState {
  return {
    subscribed: true,
    history: [{ source: 'finalizar', givenAt: '2026-12-01T12:00:00Z', order: { orderId: '0190f3c4-5e1a-7b2c-8d3e-00000000f001', orderNumber: 'P-0231' } }],
    ...overrides,
  }
}

/**
 * shell answers what every campaigns screen reads around its own data: the
 * Anúncios shell (session, settings, Hoje, Meta) and the WhatsApp account. With
 * `whatsapp: null` the account is not answered, which is a server with WhatsApp
 * campaigns off (404, the default of every test).
 */
export function shell(permissions: Permission[], options: { role?: 'owner' | 'admin' | 'staff'; whatsapp?: WhatsAppAccount | null } = {}) {
  const connected = options.whatsapp === undefined ? account() : options.whatsapp
  const handlers = adsShell(permissions, { role: options.role })
  return connected === null ? handlers : [...handlers, http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json(connected))]
}
