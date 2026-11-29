import { vi } from 'vitest'

/** Default room an async wait gets, and how often it looks again. */
const defaults = { timeout: 5000, interval: 20 }

/**
 * waitFor is `vi.waitFor` with room to spare: Vitest's own default of one
 * second is too short when CI runs dozens of workers with coverage. A wait
 * that passes still returns on the first check that does, so the longer limit
 * only matters to a test that is about to fail. Options a call passes win.
 */
export function waitFor<T>(callback: () => T | Promise<T>, options: { timeout?: number; interval?: number } = {}): Promise<T> {
  return vi.waitFor(callback, { ...defaults, ...options }) as Promise<T>
}
