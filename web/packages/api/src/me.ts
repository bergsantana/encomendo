import type { ClientProfile } from './clientAuth'
import type { HttpClient } from './http'
import { type PageRequest, queryString } from './query'
import type { StoreTracking } from './store'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** RenameClientRequest is the body of PUT /me: the new name (blank clears it) and the profile's `version`. */
export type RenameClientRequest = Schemas['RenameClientRequest']
/** ClientOrderSummary is one card of Minhas encomendas. */
export type ClientOrderSummary = Schemas['ClientOrderSummary']
/** ClientOrderPage is one page of Minhas encomendas, newest first. */
export type ClientOrderPage = Schemas['ClientOrderPage']

// These calls need the client session, so none is anonymous: the client's
// hooks send the bearer and refresh once on a 401 (ADR 0033).

const me = '/api/v1/me'

/** getClientProfile calls GET /api/v1/me. A staff or missing token throws `unauthenticated`. */
export function getClientProfile(client: HttpClient): Promise<ClientProfile> {
  return client.get<ClientProfile>(me)
}

/** renameClient calls PUT /api/v1/me ("Seu nome"). A stale `version` throws `version_conflict`. */
export function renameClient(client: HttpClient, body: RenameClientRequest): Promise<ClientProfile> {
  return client.put<ClientProfile>(me, body)
}

/** listClientOrders calls GET /api/v1/me/orders: the client's orders across stores, newest first. */
export function listClientOrders(client: HttpClient, page: PageRequest = {}): Promise<ClientOrderPage> {
  return client.get<ClientOrderPage>(`${me}/orders${queryString({ cursor: page.cursor, limit: page.limit })}`)
}

/** getClientOrder calls GET /api/v1/me/orders/{orderId}: the tracking view of one of the client's orders; another account's id throws `not_found`. */
export function getClientOrder(client: HttpClient, orderId: string): Promise<StoreTracking> {
  return client.get<StoreTracking>(`${me}/orders/${encodeURIComponent(orderId)}`)
}

/**
 * deleteClientAccount calls DELETE /api/v1/me ("Excluir minha conta"). Every
 * session of the account ends and the server clears the client cookie; the
 * orders stay in their stores, unlinked, and tracking links keep working.
 */
export async function deleteClientAccount(client: HttpClient): Promise<void> {
  await client.delete<unknown>(me)
}
