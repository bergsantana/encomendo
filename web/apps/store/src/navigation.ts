/**
 * leave sends the browser to another host (a store page, after Google signed
 * the client in on `conta`; Asaas's page, to type a card). It is its own
 * module so a test can replace it: a page cannot really leave inside jsdom.
 * Callers pass only a URL that `parseVolta` or `safeUrl` accepted.
 */
export function leave(url: string): void {
  window.location.assign(url)
}

/**
 * openInNewTab opens a URL beside the store page, for a payment page Asaas
 * would not return the client from (ADR 0039, answer 22). It resolves whether
 * the browser allowed it: a pop-up blocker may not, and the caller then shows
 * a link. The `noopener` feature is not used because it makes `open` answer
 * null always; the opener is cut by hand, so the new tab cannot reach this page.
 */
export function openInNewTab(url: string): boolean {
  const opened = window.open(url, '_blank')
  if (opened === null) return false
  opened.opener = null
  return true
}
