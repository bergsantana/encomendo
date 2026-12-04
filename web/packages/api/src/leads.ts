import type { HttpClient } from './http'
import { queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** LeadStatus is `new` "Novo", `talking` "Em conversa", `converted` "Virou pedido" (final) or `lost` "Perdido". */
export type LeadStatus = Schemas['LeadStatus']
/** LeadSource says where an Interessado first came from: a Meta form (with its ad, when made in Encomendo) or the team. */
export type LeadSource = Schemas['LeadSource']
/** LeadSummary is one row of "Interessados". */
export type LeadSummary = Schemas['LeadSummary']
/** LeadPage is one page of Interessados, latest activity first. */
export type LeadPage = Schemas['LeadPage']
/** LeadAnswer is one answer of a Meta form, with the question as the form named it. */
export type LeadAnswer = Schemas['LeadAnswer']
/** LeadEntryKind is `form`, `created`, `status`, `note`, `edited` or `anonymized`. */
export type LeadEntryKind = Schemas['LeadEntryKind']
/** LeadEntry is one event of an Interessado's history. */
export type LeadEntry = Schemas['LeadEntry']
/** Lead is one Interessado with its history. */
export type Lead = Schemas['Lead']
/** NewLeadRequest is the body of "Novo interessado". */
export type NewLeadRequest = Schemas['NewLeadRequest']
/** UpdateLeadRequest is the body of "Corrigir dados": the name, the e-mail and the `version`. */
export type UpdateLeadRequest = Schemas['UpdateLeadRequest']
/** LeadStatusRequest is the body of a status move; "Novo" is never chosen by hand. */
export type LeadStatusRequest = Schemas['LeadStatusRequest']
/** LeadNoteRequest is the body of "Adicionar observação". */
export type LeadNoteRequest = Schemas['LeadNoteRequest']
/** LeadsToday is Hoje's count of Interessados in "Novo". */
export type LeadsToday = Schemas['LeadsToday']

/** LeadListFilter picks a page of the list: after `cursor`, in one status, matching `q`, with a form from one ad. */
export interface LeadListFilter {
  cursor?: string
  limit?: number
  status?: LeadStatus
  q?: string
  adId?: string
}

const leads = '/api/v1/admin/leads'

function leadPath(leadId: string): string {
  return `${leads}/${encodeURIComponent(leadId)}`
}

/**
 * listLeads calls GET …/leads (`order:read`, every role): the store's
 * Interessados, latest activity first. One whose data were erased is never
 * listed. `404` while the server's `META_ENABLED` switch is off.
 */
export function listLeads(client: HttpClient, filter: LeadListFilter = {}): Promise<LeadPage> {
  return client.get<LeadPage>(`${leads}${queryString({ cursor: filter.cursor, limit: filter.limit, status: filter.status, q: filter.q, adId: filter.adId })}`)
}

/**
 * createLead calls POST …/leads ("Novo interessado", `order:write`). A WhatsApp
 * the store already has is `409 phone_taken` with the existing Interessado in
 * `references`.
 */
export function createLead(client: HttpClient, body: NewLeadRequest): Promise<Lead> {
  return client.post<Lead>(leads, body)
}

/** getLeadsToday calls GET …/leads/today (`order:write`): the count of "Novo" for Hoje; 0, not an error, while Meta is off. */
export function getLeadsToday(client: HttpClient): Promise<LeadsToday> {
  return client.get<LeadsToday>(`${leads}/today`)
}

/**
 * getLead calls GET …/leads/{leadId} (`order:read`): one Interessado with its
 * newest 100 events. One whose data were erased still answers, with `anonymized`
 * and none of the person's data.
 */
export function getLead(client: HttpClient, leadId: string): Promise<Lead> {
  return client.get<Lead>(leadPath(leadId))
}

/**
 * updateLead calls PUT …/leads/{leadId} ("Corrigir dados", `order:write`): the
 * name and the e-mail; the WhatsApp never changes. Throws `version_conflict` and
 * `lead_anonymized` (409).
 */
export function updateLead(client: HttpClient, leadId: string, body: UpdateLeadRequest): Promise<Lead> {
  return client.put<Lead>(leadPath(leadId), body)
}

/**
 * moveLead calls POST …/leads/{leadId}/status (`order:write`). A move the status
 * does not allow is `409 invalid_transition`; also `version_conflict` and
 * `lead_anonymized`.
 */
export function moveLead(client: HttpClient, leadId: string, body: LeadStatusRequest): Promise<Lead> {
  return client.post<Lead>(`${leadPath(leadId)}/status`, body)
}

/** addLeadNote calls POST …/leads/{leadId}/notes ("Adicionar observação", `order:write`). It takes no `version`; an erased Interessado is `409 lead_anonymized`. */
export function addLeadNote(client: HttpClient, leadId: string, body: LeadNoteRequest): Promise<Lead> {
  return client.post<Lead>(`${leadPath(leadId)}/notes`, body)
}

/**
 * anonymizeLead calls POST …/leads/{leadId}/anonymize ("Apagar dados",
 * `order:manage`, Dono and Admin): the person's data are erased now, for good.
 * One already erased answers as it is.
 */
export function anonymizeLead(client: HttpClient, leadId: string, version: number): Promise<Lead> {
  return client.post<Lead>(`${leadPath(leadId)}/anonymize`, { version })
}
