/**
 * isWhatsappUrl says whether a link the API returned is a `wa.me` link: it is
 * parsed, and has to be `https`, on the host `wa.me` exactly, with no
 * credentials and no port. A plain prefix check would let
 * `https://wa.me@evil.example/` through. Every place that offers or opens such
 * a link asks this first.
 */
export function isWhatsappUrl(url: string): boolean {
  let parsed: URL
  try {
    parsed = new URL(url)
  } catch {
    return false
  }
  return parsed.protocol === 'https:' && parsed.hostname === 'wa.me' && parsed.username === '' && parsed.password === '' && parsed.port === ''
}

/**
 * openWhatsapp opens a `wa.me` link the API returned, in a new tab, without
 * letting the page it opens reach this one. The client never builds such a
 * link: the API makes it, with the message in it (docs/product, "WhatsApp
 * messages"). Anything that is not a `wa.me` link (`isWhatsappUrl`) is
 * ignored, so a wrong answer can never send the person somewhere else. The
 * Android shell opens it outside the app (ADR 0029).
 */
export function openWhatsapp(url: string): void {
  if (!isWhatsappUrl(url)) return
  window.open(url, '_blank', 'noopener')
}
