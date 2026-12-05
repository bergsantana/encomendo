import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import { queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** WhatsAppSignup is what `FB.login` needs to open Meta's Embedded Signup: the app, the configuration, the Graph version and a single-use `state`. Nothing secret. */
export type WhatsAppSignup = Schemas['WhatsAppSignup']
/** CompleteWhatsAppSignupRequest is what Meta's popup answered: the `state`, the `code` and the two ids Meta posted to the page. */
export type CompleteWhatsAppSignupRequest = Schemas['CompleteWhatsAppSignupRequest']
/** WhatsAppAccount is the store's WhatsApp account for campaigns, as Configurações › Anúncios shows it. Never a token. */
export type WhatsAppAccount = Schemas['WhatsAppAccount']

/** NewsConsentSource is where an aceite de novidades was given: `finalizar`, `staff` or `lead_form`. */
export type NewsConsentSource = Schemas['NewsConsentSource']
/** NewsConsentCloseSource is how an aceite ended: `reply_stop`, `staff`, `whatsapp_stop` or `erased`. */
export type NewsConsentCloseSource = Schemas['NewsConsentCloseSource']
/** NewsConsent is one aceite, from the "yes" to its end; append-only. */
export type NewsConsent = Schemas['NewsConsent']
/** NewsConsentState is "Novidades pelo WhatsApp" of one number: whether it receives now and the newest 50 aceites. */
export type NewsConsentState = Schemas['NewsConsentState']

/** MessageTemplateStatus is Meta's review of a template: `pending`, `approved`, `rejected`, `paused` or `disabled`. */
export type MessageTemplateStatus = Schemas['MessageTemplateStatus']
/** TemplateButtonInput is the optional URL button of a new template: its text and where on the store page it leads. */
export type TemplateButtonInput = Schemas['TemplateButtonInput']
/** TemplateButton is the button as Meta reviewed it, with its fixed address. */
export type TemplateButton = Schemas['TemplateButton']
/** MessageTemplate is one modelo de mensagem. */
export type MessageTemplate = Schemas['MessageTemplate']
/** MessageTemplateList is every template of the store not deleted, newest first. */
export type MessageTemplateList = Schemas['MessageTemplateList']
/** NewMessageTemplateRequest is the body of "Novo modelo": a plain name, the message and an optional button. */
export type NewMessageTemplateRequest = Schemas['NewMessageTemplateRequest']

/** CampaignStatus is `draft`, `sending`, `sent` or `cancelled`. */
export type CampaignStatus = Schemas['CampaignStatus']
/** CampaignAudience says who receives: everyone with an aceite, recent customers, or Interessados in one status. */
export type CampaignAudience = Schemas['CampaignAudience']
/** AudiencePreviewRequest is the body of the live count: the audience and, when picked, the template. */
export type AudiencePreviewRequest = Schemas['AudiencePreviewRequest']
/** AudiencePreview is the count and the estimated cost of an audience, computed by the server. */
export type AudiencePreview = Schemas['AudiencePreview']
/** CampaignFailures is why messages failed, by Meta's error. */
export type CampaignFailures = Schemas['CampaignFailures']
/** CampaignResults are a started campaign's counts; never who. */
export type CampaignResults = Schemas['CampaignResults']
/** CampaignTemplateRef is the template of a campaign, as the rows show it. */
export type CampaignTemplateRef = Schemas['CampaignTemplateRef']
/** CampaignSummary is one row of "Campanhas de WhatsApp". */
export type CampaignSummary = Schemas['CampaignSummary']
/** CampaignPage is one page of campaigns, newest first. */
export type CampaignPage = Schemas['CampaignPage']
/** Campaign is one campaign with its count (draft) or its results. */
export type Campaign = Schemas['Campaign']
/** CampaignRequest is the body of "Nova campanha" and "Salvar rascunho". */
export type CampaignRequest = Schemas['CampaignRequest']
/** UpdateCampaignRequest is "Salvar rascunho" on an existing draft: the same fields and the `version` read. */
export type UpdateCampaignRequest = Schemas['UpdateCampaignRequest']
/** SendCampaignRequest is the body of "Enviar campanha": the `version` and the `expectedRecipients` the person confirmed. */
export type SendCampaignRequest = Schemas['SendCampaignRequest']

/** CampaignListFilter picks a page of the list: after `cursor`, only campaigns in `status`. */
export interface CampaignListFilter {
  cursor?: string
  limit?: number
  status?: CampaignStatus
}

const campaigns = '/api/v1/admin/campaigns'
const whatsapp = `${campaigns}/whatsapp`
const templates = '/api/v1/admin/message-templates'

function campaignPath(campaignId: string, tail = ''): string {
  return `${campaigns}/${encodeURIComponent(campaignId)}${tail}`
}

function templatePath(templateId: string): string {
  return `${templates}/${encodeURIComponent(templateId)}`
}

/**
 * startWhatsAppSignup calls POST …/campaigns/whatsapp/signup ("Conectar o
 * WhatsApp", `ads:connect`, the Dono): what the admin opens Meta's Embedded
 * Signup with. `state` is single use and lives 10 minutes. `404` while WhatsApp
 * campaigns are off on the server.
 */
export function startWhatsAppSignup(client: HttpClient): Promise<WhatsAppSignup> {
  return client.post<WhatsAppSignup>(`${whatsapp}/signup`, {})
}

/**
 * getWhatsAppAccount calls GET …/campaigns/whatsapp/account (`ads:read`): the
 * account as the worker last read it; state `none` for a store that never
 * connected. `404` while WhatsApp campaigns are off, which is how the screens
 * know to hide them.
 */
export function getWhatsAppAccount(client: HttpClient): Promise<WhatsAppAccount> {
  return client.get<WhatsAppAccount>(`${whatsapp}/account`)
}

/**
 * completeWhatsAppSignup calls POST …/campaigns/whatsapp/account (`ads:connect`)
 * with what Meta's popup answered. A number already connected to another store
 * is a 400 on `phoneNumberId`; an old `state` is a 400 on `state`; Meta
 * refusing is `provider_refused` (422) and not answering `provider_unavailable`
 * (503).
 */
export function completeWhatsAppSignup(client: HttpClient, body: CompleteWhatsAppSignupRequest): Promise<WhatsAppAccount> {
  return client.post<WhatsAppAccount>(`${whatsapp}/account`, body)
}

/** disconnectWhatsApp calls DELETE …/campaigns/whatsapp/account ("Desconectar", `ads:connect`): forgets the token and cancels a campaign in `sending`. */
export async function disconnectWhatsApp(client: HttpClient): Promise<void> {
  await client.delete<unknown>(`${whatsapp}/account`)
}

/** listMessageTemplates calls GET …/message-templates (`ads:read`): the store's templates, newest first, with the review status Meta last said. */
export function listMessageTemplates(client: HttpClient): Promise<MessageTemplateList> {
  return client.get<MessageTemplateList>(templates)
}

/**
 * createMessageTemplate calls POST …/message-templates ("Enviar para análise",
 * `ads:manage`). `idempotencyKey` is made once per user action and sent again
 * unchanged on a retry, so a second click never makes a second template at
 * Meta. The answer is the template `pending`. Throws `whatsapp_not_connected`
 * and `store_not_published` (409), `provider_refused` (422) and
 * `provider_unavailable` (503).
 */
export function createMessageTemplate(client: HttpClient, body: NewMessageTemplateRequest, idempotencyKey: string): Promise<MessageTemplate> {
  return client.post<MessageTemplate>(templates, body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** deleteMessageTemplate calls DELETE …/message-templates/{templateId} ("Excluir", `ads:manage`). `template_in_use` (409) names the campaigns in `references`. */
export async function deleteMessageTemplate(client: HttpClient, templateId: string): Promise<void> {
  await client.delete<unknown>(templatePath(templateId))
}

/** listCampaigns calls GET …/campaigns (`ads:read`): the store's campaigns, newest first, counts only. */
export function listCampaigns(client: HttpClient, filter: CampaignListFilter = {}): Promise<CampaignPage> {
  return client.get<CampaignPage>(`${campaigns}${queryString({ cursor: filter.cursor, limit: filter.limit, status: filter.status })}`)
}

/** createCampaign calls POST …/campaigns ("Salvar rascunho", `ads:manage`): a draft sends nothing. */
export function createCampaign(client: HttpClient, body: CampaignRequest): Promise<Campaign> {
  return client.post<Campaign>(campaigns, body)
}

/**
 * previewCampaignAudience calls POST …/campaigns/audience (`ads:manage`): the
 * count and the estimated cost of an audience now, as the server computes them.
 * Nothing is written. Pass `signal` to drop an answer that a newer choice made
 * stale.
 */
export function previewCampaignAudience(client: HttpClient, body: AudiencePreviewRequest, options: { signal?: AbortSignal } = {}): Promise<AudiencePreview> {
  return client.post<AudiencePreview>(`${campaigns}/audience`, body, options)
}

/** getCampaign calls GET …/campaigns/{campaignId} (`ads:read`): a draft with its `preview`, a started campaign with its `results`. */
export function getCampaign(client: HttpClient, campaignId: string): Promise<Campaign> {
  return client.get<Campaign>(campaignPath(campaignId))
}

/** updateCampaign calls PUT …/campaigns/{campaignId} ("Salvar rascunho", `ads:manage`); only a draft, and a stale `version` is `version_conflict`. */
export function updateCampaign(client: HttpClient, campaignId: string, body: UpdateCampaignRequest): Promise<Campaign> {
  return client.put<Campaign>(campaignPath(campaignId), body)
}

/** deleteCampaignDraft calls DELETE …/campaigns/{campaignId} ("Excluir rascunho", `ads:manage`); only a draft. */
export async function deleteCampaignDraft(client: HttpClient, campaignId: string): Promise<void> {
  await client.delete<unknown>(campaignPath(campaignId))
}

/**
 * sendCampaign calls POST …/campaigns/{campaignId}/send ("Enviar campanha",
 * `ads:manage`). `expectedRecipients` is the count the person confirmed; when
 * the server's recount differs nothing starts and `audience_changed` (409)
 * carries the new count in `audiencePreview`. `idempotencyKey` is made once per
 * click and sent again on a retry.
 */
export function sendCampaign(client: HttpClient, campaignId: string, body: SendCampaignRequest, idempotencyKey: string): Promise<Campaign> {
  return client.post<Campaign>(campaignPath(campaignId, '/send'), body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** cancelCampaign calls POST …/campaigns/{campaignId}/cancel ("Cancelar envio", `ads:manage`): only a campaign in `sending`; what already went stays sent. */
export function cancelCampaign(client: HttpClient, campaignId: string, version: number): Promise<Campaign> {
  return client.post<Campaign>(campaignPath(campaignId, '/cancel'), { version })
}

/** getCustomerNewsConsent calls GET …/customers/{customerId}/whatsapp-news (`order:read`): "Novidades pelo WhatsApp" of the customer's number, with its history. */
export function getCustomerNewsConsent(client: HttpClient, customerId: string): Promise<NewsConsentState> {
  return client.get<NewsConsentState>(`/api/v1/admin/customers/${encodeURIComponent(customerId)}/whatsapp-news`)
}

/** setCustomerNewsConsent calls PUT …/customers/{customerId}/whatsapp-news (`order:write`): "Marcar que quer receber" (`true`) or "Parar de enviar" (`false`). Idempotent. */
export function setCustomerNewsConsent(client: HttpClient, customerId: string, subscribed: boolean): Promise<NewsConsentState> {
  return client.put<NewsConsentState>(`/api/v1/admin/customers/${encodeURIComponent(customerId)}/whatsapp-news`, { subscribed })
}

/** getLeadNewsConsent calls GET …/leads/{leadId}/whatsapp-news (`order:read`); an erased Interessado answers `lead_anonymized` (409). */
export function getLeadNewsConsent(client: HttpClient, leadId: string): Promise<NewsConsentState> {
  return client.get<NewsConsentState>(`/api/v1/admin/leads/${encodeURIComponent(leadId)}/whatsapp-news`)
}

/** setLeadNewsConsent calls PUT …/leads/{leadId}/whatsapp-news (`order:write`), as `setCustomerNewsConsent`. */
export function setLeadNewsConsent(client: HttpClient, leadId: string, subscribed: boolean): Promise<NewsConsentState> {
  return client.put<NewsConsentState>(`/api/v1/admin/leads/${encodeURIComponent(leadId)}/whatsapp-news`, { subscribed })
}
