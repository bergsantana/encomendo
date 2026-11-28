import { onBeforeUnmount, onMounted } from 'vue'

/**
 * useNoReferrer sets `<meta name="referrer" content="no-referrer">` while the
 * screen is open, so a click or a request from a page whose URL holds a
 * tracking token never sends it in `Referer` (docs/api/openapi.yaml, "Tracking
 * tokens are secrets"). The server also sends the header on `/p/*`; this covers
 * the single-page app after it moves between routes.
 */
export function useNoReferrer(): void {
  let meta: HTMLMetaElement | null = null
  onMounted(() => {
    meta = document.createElement('meta')
    meta.name = 'referrer'
    meta.content = 'no-referrer'
    document.head.append(meta)
  })
  onBeforeUnmount(() => {
    meta?.remove()
    meta = null
  })
}
