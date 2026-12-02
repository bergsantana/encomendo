import type { PaletteColour } from '@encomendo/api'

/**
 * paletteColours are the ten "Cor da loja" swatches the owner picks from, in
 * the order the builder lists them. The API sends only the key; the hex values
 * live here, and the admin preview and the store page read the same table.
 */
export const paletteColours: readonly PaletteColour[] = [
  'grafite',
  'azul',
  'verde',
  'vinho',
  'laranja',
  'petroleo',
  'roxo',
  'marrom',
  'oliva',
  'indigo',
]

/**
 * paletteHex is the brand colour of each swatch. Every one is dark enough for
 * white text at WCAG AA (4.5:1; `palette.test.ts` proves it), because the
 * brand colour is only ever a ground for white text: the header band and the
 * main button (docs/product/design-document.md, Milestone 7 screens).
 */
export const paletteHex: Record<PaletteColour, string> = {
  grafite: '#1B1D20',
  azul: '#1F4E8C',
  verde: '#1E6B3C',
  vinho: '#7A1F34',
  laranja: '#A5430B',
  petroleo: '#0F5C63',
  roxo: '#5E3A78',
  marrom: '#6B4423',
  oliva: '#5C6420',
  indigo: '#353C8F',
}

/**
 * paletteHexFor is the hex of a swatch the server named, as a string: a key
 * that is not one of the ten own entries (a prototype name such as
 * `constructor`, or a swatch this build does not know) reads as graphite,
 * never as something off the table's prototype chain.
 */
export function paletteHexFor(colour: string): string {
  return Object.hasOwn(paletteHex, colour) ? paletteHex[colour as PaletteColour] : paletteHex.grafite
}

/** paletteNames are the swatch names the builder shows ("Aparência"). */
export const paletteNames: Record<PaletteColour, string> = {
  grafite: 'Grafite',
  azul: 'Azul',
  verde: 'Verde',
  vinho: 'Vinho',
  laranja: 'Laranja queimado',
  petroleo: 'Petróleo',
  roxo: 'Roxo',
  marrom: 'Marrom',
  oliva: 'Oliva',
  indigo: 'Índigo',
}

/**
 * brandStyle is the inline style that gives the store's root the brand
 * colour: the main button (`BaseButton` primary reads `--enc-primary`) and
 * `--enc-brand` for the header band. Graphite does actions everywhere else.
 */
export function brandStyle(colour: PaletteColour): Record<string, string> {
  return { '--enc-primary': paletteHexFor(colour), '--enc-brand': paletteHexFor(colour) }
}

/** contrastWithWhite is the WCAG contrast ratio of white text on `hex`, from 1 to 21. */
export function contrastWithWhite(hex: string): number {
  const [red, green, blue] = [1, 3, 5].map((start) => {
    const channel = Number.parseInt(hex.slice(start, start + 2), 16) / 255
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
  })
  const luminance = 0.2126 * (red ?? 0) + 0.7152 * (green ?? 0) + 0.0722 * (blue ?? 0)
  return 1.05 / (luminance + 0.05)
}
