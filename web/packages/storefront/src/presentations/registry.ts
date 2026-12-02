import type { PaletteColour } from '@encomendo/api'
import type { Component } from 'vue'

import { classica } from './classica'
import { custom } from './custom'
import { esportiva } from './esportiva'
import type { StyleKey } from './keys'

/**
 * StyleEntry is the code behind one style: its home composition, which header
 * it draws, the display font it loads and the swatch it suggests. It holds no
 * pt-BR name (the names come from `Template.presentations`) and no price,
 * deposit or date (ADR 0036).
 */
export interface StyleEntry {
  key: StyleKey
  /** home is the StoreHome composition; it takes the same props as Padrão's. */
  home: Component
  /** header is the colour of the header band: the owner's swatch, or graphite. */
  header: 'brand' | 'graphite'
  /** loadFont loads the style's display face; a static `import()` arrow, never built from a server string. */
  loadFont: () => Promise<unknown>
  /** suggestedColour is offered in the editor ("Sugestão de cor para este estilo"), never applied. */
  suggestedColour?: PaletteColour
}

/**
 * Adding a style is one import line and one entry line below, plus its
 * `presentationKeys` entry and its Go key. Nothing else reads the style's
 * folder.
 */
const entries: readonly StyleEntry[] = [custom, classica, esportiva]

/** styleRegistry is the styles with code behind them, by key. Read it only through `presentationFor`. */
export const styleRegistry: ReadonlyMap<string, StyleEntry> = new Map(entries.map((entry) => [entry.key, entry]))

/**
 * presentationFor returns the style for a key the server sent, or undefined,
 * which every caller reads as Padrão. It is `Map.get` and nothing else, so
 * 'constructor', '__proto__', an unknown key and no key all fall back, and a
 * server string never selects code (ADR 0036).
 */
export function presentationFor(key: string | undefined): StyleEntry | undefined {
  return key === undefined ? undefined : styleRegistry.get(key)
}
