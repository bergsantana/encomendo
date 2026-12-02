import { describe, expect, it } from 'vitest'

import { brandStyle, contrastWithWhite, paletteColours, paletteHex, paletteHexFor, paletteNames } from './palette'

function rgb(hex: string): number[] {
  return [1, 3, 5].map((start) => Number.parseInt(hex.slice(start, start + 2), 16))
}

describe('the palette', () => {
  it('has the ten swatches of the contract, each with a hex and a name', () => {
    expect(paletteColours).toHaveLength(10)
    for (const colour of paletteColours) {
      expect(paletteHex[colour]).toMatch(/^#[0-9A-F]{6}$/)
      expect(paletteNames[colour]).not.toBe('')
    }
  })

  it('keeps graphite as #1B1D20', () => {
    expect(paletteHex.grafite).toBe('#1B1D20')
  })

  it.each(paletteColours)('%s has WCAG AA contrast (4.5:1) with white text', (colour) => {
    expect(contrastWithWhite(paletteHex[colour])).toBeGreaterThanOrEqual(4.5)
  })

  it('measures contrast correctly at the ends', () => {
    expect(contrastWithWhite('#000000')).toBeCloseTo(21, 0)
    expect(contrastWithWhite('#FFFFFF')).toBeCloseTo(1, 1)
  })

  it('keeps the swatches distinct from each other', () => {
    for (const [index, first] of paletteColours.entries()) {
      for (const second of paletteColours.slice(index + 1)) {
        const [a, b] = [rgb(paletteHex[first]), rgb(paletteHex[second])]
        const distance = Math.hypot(...a.map((value, channel) => value - (b[channel] ?? 0)))
        expect(distance, `${first} and ${second}`).toBeGreaterThan(25)
      }
    }
  })

  it('gives the root the brand colour for the main button and the header', () => {
    expect(brandStyle('vinho')).toEqual({ '--enc-primary': '#7A1F34', '--enc-brand': '#7A1F34' })
  })

  it.each(['constructor', '__proto__', 'toString', 'hasOwnProperty', 'rosa', ''])('reads the server string %j as graphite, never from the prototype', (colour) => {
    expect(paletteHexFor(colour)).toBe(paletteHex.grafite)
    expect(brandStyle(colour as never)).toEqual({ '--enc-primary': paletteHex.grafite, '--enc-brand': paletteHex.grafite })
  })

  it.each(paletteColours)('reads %s as its own hex', (colour) => {
    expect(paletteHexFor(colour)).toBe(paletteHex[colour])
  })
})
