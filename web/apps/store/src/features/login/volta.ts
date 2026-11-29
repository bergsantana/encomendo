import { resolveSite, type Site } from '../../site'
import { wellFormedSlug } from '../../slug'

/**
 * Volta is where a sign-in goes next. A `path` stays on this host (the router
 * opens it); a `store` is the full URL of a store page, only ever accepted on
 * the `conta` host, which is how Google sends the client back to the store.
 */
export type Volta = { kind: 'path'; path: string } | { kind: 'store'; url: string }

// Backslashes and ASCII control characters: a browser drops tabs and newlines
// and reads "\" as "/", so "/\evil.example" would name another host.
// eslint-disable-next-line no-control-regex -- the control characters are the point
const unsafeCharacters = /[\u0000-\u001f\u007f\\]/

/** RouteNamer says which route a path opens (the router's own answer), so Entrar is refused by what it is and not by how it is spelled. */
export type RouteNamer = (path: string) => string | symbol | null | undefined

const maxLength = 2000
const placeholder = 'https://x.invalid'

/**
 * parseVolta checks the `volta` of `/entrar?volta=…` and returns where to go,
 * or null when it is not safe (the caller then goes to Minhas encomendas).
 * The rules are docs/adr/0033, "Google":
 *  - on any host, a path of this host: it starts with one "/", resolves to the
 *    same origin, and is not the Entrar route itself (`routeName` says which
 *    route a path opens, so "/entrar/" and "/entrar?x" count too);
 *  - on `conta` only, an absolute URL: `https:` (`http:` only for the local
 *    base domain `localhost`), no user or password, no port (outside
 *    localhost), and a host that is exactly `{slug}.{base}` of a valid,
 *    unreserved slug other than `conta`.
 * It parses with `new URL`; it never matches the host with a regular
 * expression over the raw text, which "https://evil.example\@store.base" and
 * "https://store.base.evil.example" would fool.
 */
export function parseVolta(raw: string | null | undefined, site: Site, baseDomain: string, routeName: RouteNamer = () => undefined): Volta | null {
  if (raw === null || raw === undefined || raw === '' || raw.length > maxLength || unsafeCharacters.test(raw)) return null
  if (raw.startsWith('/')) return parsePath(raw, routeName)
  if (site.kind !== 'account') return null
  return parseStoreUrl(raw, baseDomain)
}

function parsePath(raw: string, routeName: RouteNamer): Volta | null {
  if (raw.startsWith('//')) return null
  try {
    const url = new URL(raw, placeholder)
    if (url.origin !== placeholder || url.pathname.startsWith('//')) return null
    const path = `${url.pathname}${url.search}${url.hash}`
    if (routeName(path) === 'entrar') return null
    return { kind: 'path', path }
  } catch {
    return null
  }
}

function parseStoreUrl(raw: string, baseDomain: string): Volta | null {
  let url: URL
  try {
    url = new URL(raw)
  } catch {
    return null
  }
  const local = baseDomain.toLowerCase() === 'localhost'
  const protocolOk = url.protocol === 'https:' || (local && url.protocol === 'http:')
  if (!protocolOk || url.username !== '' || url.password !== '') return null
  if (url.port !== '' && !local) return null
  const resolved = resolveSite(url.hostname, baseDomain)
  if (resolved.kind !== 'store' || !wellFormedSlug(resolved.slug)) return null
  // A tracking link never travels in a URL of another host: the token stays on `/p/`.
  if (url.pathname.startsWith('/p/')) return null
  return { kind: 'store', url: `${url.origin}${url.pathname}${url.search}${url.hash}` }
}
