/**
 * baseDomain is the domain the store subdomains hang from: encomendo.com.br in
 * production, localhost locally.
 */
export const baseDomain: string = import.meta.env.VITE_STORE_BASE_DOMAIN ?? 'encomendo.com.br'

/**
 * googleClientId is the OAuth client of Google Identity Services. Empty means
 * Google sign-in is off: no button on `conta`, no link on a store page.
 */
export const googleClientId: string = import.meta.env.VITE_GOOGLE_CLIENT_ID ?? ''

/**
 * originOf builds the origin of a host of this deployment: `conta` or a store
 * slug under the base domain. Locally the dev server's port is kept; in
 * production the hosts have none (the `volta` check refuses any other port).
 */
export function originOf(label: string, base: string = baseDomain, where: Pick<Location, 'protocol' | 'port'> = window.location): string {
  const port = base === 'localhost' && where.port !== '' ? `:${where.port}` : ''
  return `${where.protocol}//${label}.${base}${port}`
}
