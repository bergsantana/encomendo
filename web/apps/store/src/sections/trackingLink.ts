/**
 * trackingToken reads the order token out of what a client pasted: the whole
 * link the store sent ("https://altarpm.encomendo.com.br/p/{token}") or only
 * the token. A link of another host is refused here, so a token of another
 * store is never sent to this store's API. It returns null for anything else.
 * The token is a secret: it goes only to `/p/{token}`, never to a log or a URL
 * of any other shape.
 */
export function trackingToken(pasted: string, host: string): string | null {
  const text = pasted.trim()
  if (text === '') return null
  if (!text.includes('/')) return tokenShape.test(text) ? text : null
  try {
    const link = new URL(/^[a-z][a-z0-9+.-]*:/i.test(text) ? text : `https://${text}`)
    if (link.host.toLowerCase() !== host.toLowerCase()) return null
    const match = /^\/p\/([^/]+)\/?$/.exec(link.pathname)
    const token = match?.[1] === undefined ? '' : decodeURIComponent(match[1])
    return tokenShape.test(token) ? token : null
  } catch {
    return null
  }
}

const tokenShape = /^[A-Za-z0-9_-]{1,200}$/
