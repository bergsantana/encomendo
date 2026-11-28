import { type InjectionKey, inject } from 'vue'

import type { Site } from './site'

/** siteKey is how `App` hands the site of the Host to the views. */
export const siteKey: InjectionKey<Site> = Symbol('site')

/** useSite returns the site of the Host: a store, the `conta` host or an unknown one. */
export function useSite(): Site {
  return inject(siteKey, { kind: 'unknown' })
}

/** useStoreSlug returns the slug of the store this page belongs to, or '' on the `conta` host. */
export function useStoreSlug(): string {
  const site = useSite()
  return site.kind === 'store' ? site.slug : ''
}
