/**
 * useNoReferrer sets `<meta name="referrer" content="no-referrer">` as the
 * screen is set up, before anything on it loads a script or sends a request,
 * so a click or a request from a page whose URL may hold a tracking token
 * never sends it in `Referer` (docs/api/openapi.yaml, "Tracking tokens are
 * secrets"). The server also sends the header on `/p/*`; this covers the
 * single-page app after it moves between routes. The meta stays for the life
 * of the page: removing it would not reset a policy already applied, and
 * `no-referrer` is harmless on every other screen of the app.
 */
export function useNoReferrer(): void {
  if (document.head.querySelector('meta[name="referrer"][content="no-referrer"]') !== null) return
  const meta = document.createElement('meta')
  meta.name = 'referrer'
  meta.content = 'no-referrer'
  document.head.append(meta)
}
