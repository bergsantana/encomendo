import type { Campaign, CampaignAudience, CampaignRequest, LeadStatus } from '@encomendo/api'

import type { FieldCheck } from '../../composables/useForm'
import { isLeadStatus } from './labels'

/** limits are the bounds of "Nova campanha": the name's length and the days of "Clientes com pedido nos últimos {n} dias". */
export const limits = { name: 100, minDays: 1, maxDays: 365, defaultDays: 90 } as const

/** AudienceKind is the choice of "Quem recebe"; '' is nothing chosen yet. */
export type AudienceKind = '' | CampaignAudience['kind']

/** CampaignDraft is "Nova campanha" as it is typed: the days stay text until they are checked. */
export interface CampaignDraft {
  name: string
  templateId: string
  kind: AudienceKind
  days: string
  leadStatus: LeadStatus | ''
}

/** emptyCampaignDraft is the form before anything is typed; "90" is where the days start. */
export function emptyCampaignDraft(): CampaignDraft {
  return { name: '', templateId: '', kind: '', days: String(limits.defaultDays), leadStatus: '' }
}

/** draftOf is a saved campaign as a form, to change it. */
export function draftOf(campaign: Campaign): CampaignDraft {
  const { audience } = campaign
  return {
    name: campaign.name,
    templateId: campaign.template.id,
    kind: audience.kind,
    days: audience.days === undefined ? String(limits.defaultDays) : String(audience.days),
    leadStatus: audience.leadStatus ?? '',
  }
}

/** wholeDays reads the days as a whole number from 1 to 365, or null. */
function wholeDays(text: string): number | null {
  if (!/^\d+$/.test(text.trim())) return null
  const days = Number(text)
  return days >= limits.minDays && days <= limits.maxDays ? days : null
}

/** audienceOf is who the draft says receives, or null while that is not complete: the count is asked only for a whole audience. */
export function audienceOf(draft: CampaignDraft): CampaignAudience | null {
  if (draft.kind === 'all_consented') return { kind: 'all_consented' }
  if (draft.kind === 'recent_customers') {
    const days = wholeDays(draft.days)
    return days === null ? null : { kind: 'recent_customers', days }
  }
  if (draft.kind === 'leads') return isLeadStatus(draft.leadStatus) ? { kind: 'leads', leadStatus: draft.leadStatus } : null
  return null
}

/** campaignChecks are the checks run before "Salvar rascunho" and "Enviar campanha" call the API; the names are the request's field paths. */
export function campaignChecks(draft: CampaignDraft): FieldCheck[] {
  const name = draft.name.trim()
  const checks: FieldCheck[] = [
    ['name', name, 'Dê um nome à campanha, com até 100 letras.', (value) => value !== '' && [...value].length <= limits.name],
    ['templateId', draft.templateId, 'Escolha um modelo.'],
    ['audience', draft.kind, 'Escolha quem recebe.'],
  ]
  if (draft.kind === 'recent_customers') checks.push(['audience.days', draft.days, 'Informe de 1 a 365 dias.', (value) => wholeDays(value) !== null])
  if (draft.kind === 'leads') checks.push(['audience.leadStatus', draft.leadStatus, 'Escolha o status dos interessados.'])
  return checks
}

/** toCampaignRequest builds the body of a save from a draft that passed its checks. */
export function toCampaignRequest(draft: CampaignDraft): CampaignRequest | null {
  const audience = audienceOf(draft)
  if (audience === null) return null
  return { name: draft.name.trim(), templateId: draft.templateId, audience }
}
