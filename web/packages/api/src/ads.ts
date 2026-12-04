import type { HttpClient } from './http'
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

const meta = '/api/v1/admin/ads/meta'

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
