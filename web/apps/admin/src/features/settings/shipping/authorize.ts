/**
 * goToAuthorization sends the browser to Melhor Envio's authorization page in
 * the same tab, so the cookie the connect call set comes back with the
 * callback. The Android shell keeps Melhor Envio's /oauth/ pages, and the
 * login they lead to, in its WebView without the native bridge (A21), so the
 * page and the redirect back stay where the cookie lives instead of opening
 * the system browser.
 * Only an http(s) address is followed, and it says whether it went. It lives
 * in its own module so a test can replace it.
 */
export function goToAuthorization(url: string): boolean {
  let target: URL
  try {
    target = new URL(url)
  } catch {
    return false
  }
  if (target.protocol !== 'https:' && target.protocol !== 'http:') return false
  window.location.assign(target.toString())
  return true
}
