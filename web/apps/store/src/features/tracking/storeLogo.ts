import type { ClientStore } from '@encomendo/api'
import { safeUrl } from '@encomendo/storefront'

import { baseDomain, originOf } from '../../config'
import { wellFormedSlug } from '../../slug'

/**
 * logoSrc is where to load the logo of a client order's store. The API gives
 * `/api/v1/store/photos/{id}`, which only resolves on that store's own host,
 * so on `conta` and on another store's page the URL is made absolute against
 * the order's store. The host is built only from a slug that passes the same
 * check as a `volta` host; any other slug, or a value that is not a plain
 * path or an https URL, gives undefined and the card shows the store's
 * initials.
 */
export function logoSrc(store: ClientStore, currentSlug: string): string | undefined {
  const url = safeUrl(store.logo?.url)
  if (url === undefined) return undefined
  if (!url.startsWith('/')) return url
  if (store.slug === currentSlug) return url
  return wellFormedSlug(store.slug) ? `${originOf(store.slug, baseDomain)}${url}` : undefined
}
