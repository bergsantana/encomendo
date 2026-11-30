import type { HttpClient } from './http'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** MyMembership is the caller's own membership in the selected store ("Minha conta"). */
export type MyMembership = Schemas['MyMembership']
/** StoreOrderNoticesInput is the body of PUT /admin/membership/notifications: the switch and the membership's `version`. */
export type StoreOrderNoticesInput = Schemas['StoreOrderNoticesInput']

/** getMyMembership calls GET /api/v1/admin/membership. Any role may; the switch is per store. */
export function getMyMembership(client: HttpClient): Promise<MyMembership> {
  return client.get<MyMembership>('/api/v1/admin/membership')
}

/**
 * setStoreOrderNotices calls PUT /api/v1/admin/membership/notifications:
 * "Avisar quando chegar um pedido pela página da loja", for the caller's own
 * membership. A stale `version` throws `version_conflict`.
 */
export function setStoreOrderNotices(client: HttpClient, body: StoreOrderNoticesInput): Promise<MyMembership> {
  return client.put<MyMembership>('/api/v1/admin/membership/notifications', body)
}
