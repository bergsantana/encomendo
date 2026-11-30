import type { HttpClient } from './http'
import { type PageRequest, queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** AuditPage is one page of Atividade, newest entry first. */
export type AuditPage = Schemas['AuditPage']
/** AuditEntry is one write of the store, explained: who, what it was about and what changed. */
export type AuditEntry = Schemas['AuditEntry']
/** AuditActor is who acted; only a staff member carries a name. */
export type AuditActor = Schemas['AuditActor']
/** AuditArea is the part of the product an entry belongs to ("Pedidos", "Catálogo" …). */
export type AuditArea = Schemas['AuditArea']
/** AuditSubject is what an entry was about, by kind and, when it has one, a label. */
export type AuditSubject = Schemas['AuditSubject']
/** AuditSubjectKind is the kind of thing an entry was about. */
export type AuditSubjectKind = Schemas['AuditSubjectKind']
/** AuditChange is one field that changed, with its label, kind and values. */
export type AuditChange = Schemas['AuditChange']
/** AuditValue is a field's value: text, whole number (cents for money), yes or no, a list, or null. */
export type AuditValue = Schemas['AuditValue']

/** AuditFilter narrows Atividade; every part is optional and the parts add up. */
export interface AuditFilter {
  area?: AuditArea
  /** actorKind is "Pessoa" when it is not one staff member; `memberId` narrows `member` to one person. */
  actorKind?: 'member' | 'system' | 'store' | 'client'
  memberId?: string
  /** from and to are civil dates ("2026-11-29") in the store's time zone, both included. */
  from?: string
  to?: string
}

/**
 * listAudit calls GET /api/v1/admin/audit: what changed in the store in the
 * last 12 months, newest first. It needs `audit:read` (Dono and Admin); the
 * Dono's pages carry cost fields, the Admin's never do. `cursor` is opaque.
 */
export function listAudit(client: HttpClient, filter: AuditFilter = {}, page: PageRequest = {}): Promise<AuditPage> {
  return client.get<AuditPage>(
    `/api/v1/admin/audit${queryString({
      area: filter.area,
      actorKind: filter.actorKind,
      memberId: filter.memberId,
      from: filter.from,
      to: filter.to,
      cursor: page.cursor,
      limit: page.limit,
    })}`,
  )
}
