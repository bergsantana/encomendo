import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import { queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** MetaConnection is the store's Meta connection: its state and, once chosen, the Page, the ad account and the dataset. Never a token. */
export type MetaConnection = Schemas['MetaConnection']
/** MetaConnectionState is `none`, `choosing`, `connected` or `needs_reconnect`. */
export type MetaConnectionState = MetaConnection['state']
/** MetaAsset is a Facebook Page or a dataset the Dono can pick, by Meta's id. */
export type MetaAsset = Schemas['MetaAsset']
/** MetaAdAccount is an ad account the Dono can pick; only one in `BRL` can be chosen. */
export type MetaAdAccount = Schemas['MetaAdAccount']
/** MetaAssets is what the store's Meta login can use: Pages, ad accounts and datasets. */
export type MetaAssets = Schemas['MetaAssets']
/** MetaAssetsChoice is the body of "Salvar" on the three pickers. */
export type MetaAssetsChoice = Schemas['MetaAssetsChoice']
/** MetaAuthorization is the Meta dialog address to send the browser to. */
export type MetaAuthorization = Schemas['MetaAuthorization']

/** AdKind is what the ad asks people to do: `traffic` "Visitar a página", `whatsapp` "Conversar no WhatsApp", `lead_form` "Formulário". */
export type AdKind = Schemas['AdKind']
/** AdStatus is `draft`, `in_review`, `active`, `paused`, `ended` or `rejected`: the six words of "Anúncios". */
export type AdStatus = Schemas['AdStatus']
/** AdIssue is why Meta does not deliver an approved ad: the payment method (`billing`) or a disabled ad account (`account_disabled`). */
export type AdIssue = Schemas['AdIssue']
/** AdTarget is what the ad shows: an item, a kit, "Monte o seu" (`build`) or the store page (`page`). */
export type AdTarget = Schemas['AdTarget']
/** AdTargetInput is the target as "Novo anúncio" sends it: the id only for an item or a kit. */
export type AdTargetInput = Schemas['AdTargetInput']
/** AdPhotoInput is the ad's photo as sent: one photo of the item or kit, or the store page's cover. */
export type AdPhotoInput = Schemas['AdPhotoInput']
/** AdPhoto is the photo of an ad, with a signed address to show it while it still exists. */
export type AdPhoto = Schemas['AdPhoto']
/** AdLeadForm is what a `lead_form` ad's form also asks, beside the name and the WhatsApp phone. */
export type AdLeadForm = Schemas['AdLeadForm']
/** AdArea is "Região": a Meta city and a radius in kilometres. */
export type AdArea = Schemas['AdArea']
/** AdSchedule is "Duração": the start day and, optionally, the end day. */
export type AdSchedule = Schemas['AdSchedule']
/** AdBudgetPlan is the server's "Até R$ {total} em {n} dias": the days counted and the planned total. */
export type AdBudgetPlan = Schemas['AdBudgetPlan']
/** AdKeyResult is the kind's own result over the ad's whole life: clicks, conversations or leads. */
export type AdKeyResult = Schemas['AdKeyResult']
/** AdDay is one day of Meta's results. */
export type AdDay = Schemas['AdDay']
/** AdTotals are sums of results; `reach` is present only on the ad's whole-life totals. */
export type AdTotals = Schemas['AdTotals']
/** AdResults are the results of a period, day by day with their sums. */
export type AdResults = Schemas['AdResults']
/** AdSummary is one row of "Anúncios". */
export type AdSummary = Schemas['AdSummary']
/** AdPage is one page of ads, newest first. */
export type AdPage = Schemas['AdPage']
/** Ad is one ad with its results. */
export type Ad = Schemas['Ad']
/** NewAdRequest is the body of "Criar anúncio". */
export type NewAdRequest = Schemas['NewAdRequest']
/** MetaCity is a city as Meta knows it, for "Região". */
export type MetaCity = Schemas['MetaCity']
/** MetaCities are the answer of the city search. */
export type MetaCities = Schemas['MetaCities']
/** MinimumBudget is the smallest daily budget Meta takes and, when the dates are given, the planned total. */
export type MinimumBudget = Schemas['MinimumBudget']
/** AdsSettings is Configurações › Anúncios › "Link da sua política de privacidade": the store's own link, Encomendo's notice and the link the next forms carry. */
export type AdsSettings = Schemas['AdsSettings']
/** AdsSettingsInput is the body of "Salvar" on the privacy link: the link, or `null` for Encomendo's notice, and the settings' `version`. */
export type AdsSettingsInput = Schemas['AdsSettingsInput']

/** AdListFilter picks a page of the list: after `cursor`, only ads in `status`. */
export interface AdListFilter {
  cursor?: string
  limit?: number
  status?: AdStatus
}

/** AdPeriod is the days a read of one ad shows, both included; leave it out for the last 30 days. */
export interface AdPeriod {
  from: string
  to: string
}

/** AdBudgetQuery is what the budget step has typed: the daily budget in centavos and the dates. */
export interface AdBudgetQuery {
  daily?: number
  start?: string
  end?: string
}

const meta = '/api/v1/admin/ads/meta'
const ads = '/api/v1/admin/ads'

function adPath(adId: string): string {
  return `${ads}/${encodeURIComponent(adId)}`
}

/**
 * getMetaConnection calls GET …/ads/meta/connection (`ads:read`). A store that
 * never connected reads state `none`. `404` while the server's `META_ENABLED`
 * switch is off.
 */
export function getMetaConnection(client: HttpClient): Promise<MetaConnection> {
  return client.get<MetaConnection>(`${meta}/connection`)
}

/**
 * startMetaConnection calls POST …/ads/meta/connect ("Conectar a Meta",
 * `ads:connect`). The answer sets the cookie that binds the callback to this
 * browser; send the browser to `url` in the same tab.
 */
export function startMetaConnection(client: HttpClient): Promise<MetaAuthorization> {
  return client.post<MetaAuthorization>(`${meta}/connect`, {})
}

/**
 * listMetaAssets calls GET …/ads/meta/assets (`ads:connect`): what the three
 * pickers offer, read from Meta each time. Throws `meta_not_connected` (409),
 * `provider_refused` (422) and `provider_unavailable` (503).
 */
export function listMetaAssets(client: HttpClient): Promise<MetaAssets> {
  return client.get<MetaAssets>(`${meta}/assets`)
}

/**
 * chooseMetaAssets calls PUT …/ads/meta/connection ("Salvar", `ads:connect`).
 * A field error names `adAccountId` (not in reais) or `pageId` (a Page another
 * store already uses). Throws `meta_not_connected` (409), `provider_refused`
 * (422) and `provider_unavailable` (503).
 */
export function chooseMetaAssets(client: HttpClient, body: MetaAssetsChoice): Promise<MetaConnection> {
  return client.put<MetaConnection>(`${meta}/connection`, body)
}

/** disconnectMeta calls DELETE …/ads/meta/connection ("Desconectar", `ads:connect`). Ads already running stay in Meta. */
export async function disconnectMeta(client: HttpClient): Promise<void> {
  await client.delete<unknown>(`${meta}/connection`)
}

/**
 * getAdMinimumBudget calls GET …/ads/meta/minimum-budget (`ads:manage`): the
 * smallest daily budget Meta takes, read from Meta (the server keeps it at most
 * 10 minutes). With `daily`, `start` and `end` all given the answer also
 * carries the plan, "Até R$ {total} em {n} dias"; a query that breaks a rule is
 * a 400 on `daily`, `start` or `end`. Throws `meta_not_connected` (409),
 * `provider_refused` (422) and `provider_unavailable` (503).
 */
export function getAdMinimumBudget(client: HttpClient, query: AdBudgetQuery = {}, options: { signal?: AbortSignal } = {}): Promise<MinimumBudget> {
  return client.get<MinimumBudget>(`${meta}/minimum-budget${queryString({ daily: query.daily, start: query.start, end: query.end })}`, options)
}

/**
 * searchMetaCities calls GET …/ads/meta/cities (`ads:manage`): with `q` (two
 * letters at least) Meta's best matches, at most 10; without it the store's own
 * city, as zero or one answer, the picker's default.
 */
export function searchMetaCities(client: HttpClient, q?: string, options: { signal?: AbortSignal } = {}): Promise<MetaCities> {
  return client.get<MetaCities>(`${meta}/cities${queryString({ q })}`, options)
}

/** listAds calls GET …/ads (`ads:read`): the store's ads, newest first, read from Encomendo only, in any connection state. */
export function listAds(client: HttpClient, filter: AdListFilter = {}): Promise<AdPage> {
  return client.get<AdPage>(`${ads}${queryString({ cursor: filter.cursor, limit: filter.limit, status: filter.status })}`)
}

/**
 * createAd calls POST …/ads ("Criar anúncio", `ads:manage`). `idempotencyKey`
 * is made once per user action (`newIdempotencyKey`) and sent again unchanged
 * on a retry, so a second click never makes a second ad at Meta; the same key
 * with another body throws `idempotency_key_reused`. When Meta refuses or does
 * not answer (422 `provider_refused`, 503 `provider_unavailable`) the draft is
 * kept and the error's `references` names it.
 */
export function createAd(client: HttpClient, body: NewAdRequest, idempotencyKey: string): Promise<Ad> {
  return client.post<Ad>(ads, body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** getAd calls GET …/ads/{adId} (`ads:read`) with its results by day: the last 30 days, or `period`. */
export function getAd(client: HttpClient, adId: string, period?: AdPeriod): Promise<Ad> {
  return client.get<Ad>(`${adPath(adId)}${queryString({ from: period?.from, to: period?.to })}`)
}

/** submitAd calls POST …/ads/{adId}/submit ("Enviar para a Meta", `ads:manage`): resumes a draft's chain at Meta. */
export function submitAd(client: HttpClient, adId: string, version: number): Promise<Ad> {
  return client.post<Ad>(`${adPath(adId)}/submit`, { version })
}

/** discardAdDraft calls POST …/ads/{adId}/discard ("Excluir rascunho", `ads:manage`); only a draft. */
export async function discardAdDraft(client: HttpClient, adId: string, version: number): Promise<void> {
  await client.post<unknown>(`${adPath(adId)}/discard`, { version })
}

/** pauseAd calls POST …/ads/{adId}/pause ("Pausar", `ads:manage`); only an active ad. */
export function pauseAd(client: HttpClient, adId: string, version: number): Promise<Ad> {
  return client.post<Ad>(`${adPath(adId)}/pause`, { version })
}

/** resumeAd calls POST …/ads/{adId}/resume ("Retomar", `ads:manage`); only a paused ad. */
export function resumeAd(client: HttpClient, adId: string, version: number): Promise<Ad> {
  return client.post<Ad>(`${adPath(adId)}/resume`, { version })
}

/** endAd calls POST …/ads/{adId}/end ("Encerrar", `ads:manage`): for good; its results stay readable. */
export function endAd(client: HttpClient, adId: string, version: number): Promise<Ad> {
  return client.post<Ad>(`${adPath(adId)}/end`, { version })
}

/**
 * changeAdBudget calls PUT …/ads/{adId}/budget ("Mudar orçamento",
 * `ads:manage`). A fifth change in a rolling hour throws `budget_change_limit`
 * (409) with `retryAt`.
 */
export function changeAdBudget(client: HttpClient, adId: string, dailyBudget: Ad['dailyBudget'], version: number): Promise<Ad> {
  return client.put<Ad>(`${adPath(adId)}/budget`, { dailyBudget, version })
}

/**
 * getAdsSettings calls GET …/ads/settings (`ads:read`): the store's own privacy
 * link, if any, the notice Encomendo serves for it and the link the next
 * "Formulário" ads will carry. It works in any connection state; `404` while the
 * server's `META_ENABLED` switch is off.
 */
export function getAdsSettings(client: HttpClient): Promise<AdsSettings> {
  return client.get<AdsSettings>(`${ads}/settings`)
}

/**
 * saveAdsSettings calls PUT …/ads/settings ("Salvar", `ads:connect`, the Dono).
 * `privacyUrl` is an `https` address, or `null` to go back to Encomendo's
 * notice; a bad one is a 400 on `privacyUrl`, and a stale `version` is `409
 * version_conflict`. The link applies to the next "Formulário" ads only.
 */
export function saveAdsSettings(client: HttpClient, body: AdsSettingsInput): Promise<AdsSettings> {
  return client.put<AdsSettings>(`${ads}/settings`, body)
}
