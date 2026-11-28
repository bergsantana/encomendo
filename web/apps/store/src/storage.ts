/**
 * tabStorage reads and writes JSON in sessionStorage under the store's own
 * key. The cart and the confirmation live there and never in localStorage: a
 * cart is for this tab's visit, and it is per store slug (docs/plans/m7-code-design.md, 6.3).
 * A browser that blocks storage just makes the page forget on reload.
 */
export interface TabStorage {
  read<T>(name: string): T | null
  write(name: string, value: unknown): void
  remove(name: string): void
}

/** createTabStorage scopes every key to one store slug. */
export function createTabStorage(slug: string): TabStorage {
  const key = (name: string): string => `encomendo:store:${slug}:${name}`
  return {
    read<T>(name: string): T | null {
      try {
        const text = sessionStorage.getItem(key(name))
        return text === null ? null : (JSON.parse(text) as T)
      } catch {
        return null
      }
    },
    write(name, value) {
      try {
        sessionStorage.setItem(key(name), JSON.stringify(value))
      } catch {
        // Storage full or blocked: the page works, it only forgets on reload.
      }
    },
    remove(name) {
      try {
        sessionStorage.removeItem(key(name))
      } catch {
        // See above.
      }
    },
  }
}
