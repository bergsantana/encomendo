/**
 * Each style has one display face, self-hosted with Fontsource, Latin subset,
 * `font-display: swap`, minimum weights (ADR 0036). Every loader is a static
 * import arrow, so no string from the server ever reaches an import, and Vite
 * splits each face into its own chunk: a store loads only the face of its
 * style. The store's CSP allows these stylesheets and forbids runtime
 * `<style>` tags.
 */

/** loadBarlowCondensed loads Custom's display face: Barlow Condensed 700 italic. */
export const loadBarlowCondensed = (): Promise<unknown> => import('@fontsource/barlow-condensed/latin-700-italic.css')

/** loadLibreBaskerville loads Clássica's display face: Libre Baskerville 400 and 700. */
export const loadLibreBaskerville = (): Promise<unknown> =>
  Promise.all([import('@fontsource/libre-baskerville/latin-400.css'), import('@fontsource/libre-baskerville/latin-700.css')])

/** loadSairaCondensed loads Esportiva's display face: Saira Condensed 600 and 700. */
export const loadSairaCondensed = (): Promise<unknown> =>
  Promise.all([import('@fontsource/saira-condensed/latin-600.css'), import('@fontsource/saira-condensed/latin-700.css')])
