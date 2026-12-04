import type { Lead, LeadSummary, MetaConnection, Permission } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { altaRpm, authSession } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { settings } from '../catalogo/testkit'
import { connectedMeta } from '../settings/ads/testkit'

// Fixtures the Interessados specs share: what GET …/leads and GET …/leads/{leadId}
// answer, written out as the API would send them, so a test can tell a screen
// that shows an answer from one that works it out.

export const leadId = '0190f3c4-5e1a-7b2c-8d3e-00000000b001'
export const secondLeadId = '0190f3c4-5e1a-7b2c-8d3e-00000000b002'
export const thirdLeadId = '0190f3c4-5e1a-7b2c-8d3e-00000000b003'
export const adOfLead = '0190f3c4-5e1a-7b2c-8d3e-00000000a001'
export const customerOfLead = '0190f3c4-5e1a-7b2c-8d3e-000000000301'
export const orderOfLead = '0190f3c4-5e1a-7b2c-8d3e-000000000401'

/** The roles' permissions as far as Interessados go (ADR 0043): everyone reads, staff writes, the Dono and the Admin may erase. */
export const owner: Permission[] = ['order:read', 'order:write', 'order:manage', 'settings:read', 'settings:write', 'ads:read', 'ads:manage', 'ads:connect', 'customer:write']
export const admin: Permission[] = ['order:read', 'order:write', 'order:manage', 'settings:read', 'ads:read', 'ads:manage', 'customer:write']
export const staff: Permission[] = ['order:read', 'order:write', 'ads:read']
export const viewer: Permission[] = ['order:read', 'ads:read']

/** problem answers like the API does when it refuses a call, with the extra fields some refusals carry. */
export function problem(status: number, code: string, title: string, extra: Record<string, unknown> = {}) {
  return HttpResponse.json({ type: 'about:blank', title, status, code, ...extra }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

export const whatsappUrl = 'https://wa.me/5592991234567?text=Ol%C3%A1%2C%20Ana!%20Aqui%20%C3%A9%20da%20Alta%20RPM.'

/** summary is one row of the list: a new Interessado from the form of an ad made in Encomendo. */
export function summary(overrides: Partial<LeadSummary> = {}): LeadSummary {
  return {
    id: leadId,
    status: 'new',
    anonymized: false,
    name: 'Ana Souza',
    phone: '5592991234567',
    whatsappUrl,
    source: { kind: 'meta_form', ad: { id: adOfLead, name: 'Banco Scrambler' } },
    lastActivityAt: '2026-12-04T15:00:00Z',
    createdAt: '2026-12-03T12:00:00Z',
    version: 2,
    ...overrides,
  }
}

/** lead is the whole Interessado of `summary`, with one form in its history. */
export function lead(overrides: Partial<Lead> = {}): Lead {
  return {
    id: leadId,
    status: 'new',
    anonymized: false,
    name: 'Ana Souza',
    phone: '5592991234567',
    email: 'ana@example.com',
    whatsappUrl,
    source: { kind: 'meta_form', ad: { id: adOfLead, name: 'Banco Scrambler' } },
    anonymizesOn: '2027-12-04',
    entries: [
      {
        kind: 'form',
        at: '2026-12-04T15:00:00Z',
        ad: { id: adOfLead, name: 'Banco Scrambler' },
        answers: [
          { key: 'full_name', label: 'Nome', value: 'Ana Souza' },
          { key: 'qual_a_sua_moto', label: 'Qual a sua moto?', value: 'Scrambler 400' },
        ],
        optIn: true,
      },
    ],
    entriesTruncated: false,
    lastActivityAt: '2026-12-04T15:00:00Z',
    createdAt: '2026-12-03T12:00:00Z',
    version: 2,
    ...overrides,
  }
}

/** erased is an Interessado whose data were erased: no name, phone or e-mail, and the history without answers or notes. */
export function erased(overrides: Partial<Lead> = {}): Lead {
  return {
    id: leadId,
    status: 'talking',
    anonymized: true,
    anonymizedAt: '2026-12-10T10:00:00Z',
    source: { kind: 'meta_form', ad: { id: adOfLead, name: 'Banco Scrambler' } },
    entries: [
      { kind: 'anonymized', at: '2026-12-10T10:00:00Z', by: { id: 'u1', name: 'Marta Dias' } },
      { kind: 'note', at: '2026-12-05T09:00:00Z', by: { id: 'u1', name: 'Marta Dias' } },
      { kind: 'form', at: '2026-12-04T15:00:00Z', ad: { id: adOfLead, name: 'Banco Scrambler' } },
    ],
    entriesTruncated: false,
    lastActivityAt: '2026-12-10T10:00:00Z',
    createdAt: '2026-12-03T12:00:00Z',
    version: 5,
    ...overrides,
  }
}

/**
 * shell answers what every Interessados screen reads around its own data: the
 * session as the given role, the store's settings (in Manaus), Hoje, and the
 * Meta connection, whose answer turns the menu entry on (a refusal turns it off).
 */
export function shell(permissions: Permission[], role: 'owner' | 'admin' | 'staff' | 'viewer' = 'owner', connection: MetaConnection | Response = connectedMeta) {
  return [
    todayHandler(),
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions, memberships: [{ tenant: altaRpm, role, status: 'active' }] }))),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings({ timeZone: 'America/Manaus' }))),
    // A refusal is cloned: the menu and the screen both read the connection, and a Response body is read once.
    http.get('*/api/v1/admin/ads/meta/connection', () => (connection instanceof Response ? connection.clone() : HttpResponse.json(connection))),
  ]
}
