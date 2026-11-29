/**
 * leave sends the browser to another host (a store page, after Google signed
 * the client in on `conta`). It is its own module so a test can replace it:
 * a page cannot really leave inside jsdom. Callers pass only a URL that
 * `parseVolta` accepted.
 */
export function leave(url: string): void {
  window.location.assign(url)
}
