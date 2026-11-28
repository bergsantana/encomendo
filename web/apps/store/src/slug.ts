/**
 * wellFormedSlug is the backend's slug rule (domain/tenancy/slug.go): 3 to 40
 * lower-case letters and digits, single hyphens inside. It is stricter than
 * the host pattern of site.ts on purpose: an IDN label such as
 * "xn--altrpm-dua" is a valid DNS label but never a store's address. Every
 * host this app builds or accepts from a store slug goes through it.
 */
export function wellFormedSlug(slug: string): boolean {
  return slug.length >= 3 && slug.length <= 40 && /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug)
}
