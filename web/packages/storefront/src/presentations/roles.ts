import type { PaletteColour } from '@encomendo/api'

import { paletteHex, paletteHexFor } from '../palette'
import type { StyleKey } from './keys'
import type { StyleEntry } from './registry'

/** graphite is the header of Custom and Esportiva; it is the palette's own Grafite. */
export const graphite = paletteHex.grafite

/** white is the ink on every header and on the owner's colour. */
export const white = '#FFFFFF'

/** StyleGround is the page ground and the surface of cards and sheets of one style. */
export interface StyleGround {
  ground: string
  surface: string
}

/**
 * styleGrounds are the grounds each style draws. Custom and Esportiva keep
 * the design system's warm grey and white; Clássica sits on ivory. The
 * owner's colour is text on these (links, prices, rules), so
 * `roles.test.ts` proves it reads at 4.5:1 on each of them for every swatch.
 */
export const styleGrounds: Record<StyleKey, StyleGround> = {
  motos_cruiser_1: { ground: '#F5F4F0', surface: '#FFFFFF' },
  motos_cruiser_2: { ground: '#F7F3EA', surface: '#FFFCF5' },
  motos_sport: { ground: '#F5F4F0', surface: '#FFFFFF' },
}

/**
 * headerBackground is the header band's fill: graphite, or the owner's swatch.
 * On graphite the owner's colour is decorative only (an underline bar), so
 * white text always has 4.5:1 on the band.
 */
export function headerBackground(header: StyleEntry['header'], colour: PaletteColour): string {
  return header === 'graphite' ? graphite : paletteHexFor(colour)
}

/**
 * roleVariables are the custom properties a style's frame sets for its
 * colours: header band and ink, ground, surface and the owner's colour as the
 * accent. They sit on the frame, below the root, so nothing outside the store
 * page reads them. Fonts, case and layout come from the style's own CSS.
 */
export function roleVariables(entry: StyleEntry, colour: PaletteColour): Record<string, string> {
  const { ground, surface } = styleGrounds[entry.key]
  return {
    '--store-header-bg': headerBackground(entry.header, colour),
    '--store-header-ink': white,
    '--store-ground': ground,
    '--store-surface': surface,
    '--store-accent': paletteHexFor(colour),
  }
}
