import { describe, expect, it } from 'vitest'

import { paletteColours, paletteHex } from '../palette'
import { presentationKeys } from './keys'
import type { StyleEntry } from './registry'
import { graphite, headerBackground, roleVariables, styleGrounds, white } from './roles'

/** luminance is the WCAG relative luminance of `#RRGGBB`. */
function luminance(hex: string): number {
  const [red, green, blue] = [1, 3, 5].map((start) => {
    const channel = Number.parseInt(hex.slice(start, start + 2), 16) / 255
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * (red ?? 0) + 0.7152 * (green ?? 0) + 0.0722 * (blue ?? 0)
}

/** contrast is the WCAG contrast ratio of two `#RRGGBB` colours, from 1 to 21. */
function contrast(first: string, second: string): number {
  const [light, dark] = [luminance(first), luminance(second)].sort((a, b) => b - a)
  return ((light ?? 0) + 0.05) / ((dark ?? 0) + 0.05)
}

const aa = 4.5

describe('the colour roles', () => {
  it('measure contrast the way the palette does', () => {
    expect(contrast(white, '#000000')).toBeCloseTo(21, 0)
    expect(contrast(white, white)).toBeCloseTo(1, 1)
    expect(contrast(white, paletteHex.vinho)).toBeGreaterThan(aa)
  })

  it('give white text 4.5:1 on graphite, the Custom and Esportiva header', () => {
    expect(graphite).toBe('#1B1D20')
    expect(contrast(white, graphite)).toBeGreaterThanOrEqual(aa)
  })

  it.each(paletteColours)('give white text 4.5:1 on %s as the Clássica header and as the main button', (colour) => {
    expect(contrast(white, headerBackground('brand', colour))).toBeGreaterThanOrEqual(aa)
    expect(contrast(white, paletteHex[colour])).toBeGreaterThanOrEqual(aa)
  })

  describe.each(presentationKeys)('%s', (key) => {
    const { ground, surface } = styleGrounds[key]

    it.each(paletteColours)('reads %s as text on its ground and on its surface at 4.5:1', (colour) => {
      expect(contrast(paletteHex[colour], ground), 'ground').toBeGreaterThanOrEqual(aa)
      expect(contrast(paletteHex[colour], surface), 'surface').toBeGreaterThanOrEqual(aa)
    })

    it('keeps the ink of the page at 4.5:1 on its ground and surface', () => {
      for (const background of [ground, surface]) {
        expect(contrast('#1B1D20', background)).toBeGreaterThanOrEqual(aa)
        expect(contrast('#545860', background)).toBeGreaterThanOrEqual(aa)
      }
    })
  })

  it('puts the owner colour on the Clássica header and graphite on the others', () => {
    const entry = (key: StyleEntry['key'], header: StyleEntry['header']): StyleEntry => ({ key, header, home: {}, loadFont: () => Promise.resolve() })

    expect(roleVariables(entry('motos_cruiser_2', 'brand'), 'vinho')).toEqual({
      '--store-header-bg': paletteHex.vinho,
      '--store-header-ink': white,
      '--store-ground': styleGrounds.motos_cruiser_2.ground,
      '--store-surface': styleGrounds.motos_cruiser_2.surface,
      '--store-accent': paletteHex.vinho,
    })
    expect(roleVariables(entry('motos_sport', 'graphite'), 'verde')).toMatchObject({
      '--store-header-bg': graphite,
      '--store-accent': paletteHex.verde,
    })
  })

  it.each(['constructor', '__proto__', 'rosa'])('falls back to graphite for the server string %j, on the header and as the accent', (colour) => {
    const brand: StyleEntry = { key: 'motos_cruiser_2', header: 'brand', home: {}, loadFont: () => Promise.resolve() }

    expect(headerBackground('brand', colour as never)).toBe(graphite)
    expect(roleVariables(brand, colour as never)).toMatchObject({ '--store-header-bg': graphite, '--store-accent': graphite })
  })
})
