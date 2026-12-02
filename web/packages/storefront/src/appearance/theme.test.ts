// @vitest-environment node
import { readFileSync } from 'node:fs'

import type { StoreThemeColours } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { adjustContrast, contrast, contrastIssues, fixPair, formatRatio, normalizeHex, presetFor, themePresets, themeVariables, withColour, type ThemeRole } from './theme'

const goTheme = readFileSync(new URL('../../../../../backend/internal/domain/portal/theme.go', import.meta.url), 'utf8')
const cases = JSON.parse(
  readFileSync(new URL('../../../../../backend/internal/domain/portal/testdata/theme_contrast.json', import.meta.url), 'utf8'),
) as { name: string; colours: StoreThemeColours; failing: string[] }[]

const garagem = presetFor('garagem')?.colours as StoreThemeColours
const claro = presetFor('claro')?.colours as StoreThemeColours

describe('the ready-made combinations', () => {
  it.each(themePresets.map((preset) => [preset.name, preset.colours] as const))('%s passes every contrast rule', (_name, colours) => {
    expect(contrastIssues(colours)).toEqual([])
  })

  it('have the keys of the backend list', () => {
    const goKeys = [...goTheme.matchAll(/\bThemePreset\s*=\s*"([a-z_]+)"/g)].map((found) => found[1])
    expect(goKeys).not.toHaveLength(0)
    expect(new Set(themePresets.map((preset) => preset.key))).toEqual(new Set(goKeys))
  })
})

describe('the shared contrast cases', () => {
  it.each(cases.map((entry) => [entry.name, entry] as const))('%s', (_name, entry) => {
    expect(contrastIssues(entry.colours).map((issue) => `${issue.fg}/${issue.bg}`)).toEqual(entry.failing)
  })
})

describe('contrast', () => {
  it('is 21 for black on white, in either order', () => {
    expect(contrast('#000000', '#FFFFFF')).toBeCloseTo(21, 5)
    expect(contrast('#FFFFFF', '#000000')).toBeCloseTo(21, 5)
  })

  it('never rounds a failing ratio up to the minimum', () => {
    expect(formatRatio(4.49)).toBe('4,4:1')
  })

  it('names the pair, the ratio and the minimum', () => {
    const [issue] = contrastIssues({ ...garagem, text: '#333333' })
    expect(issue?.message).toMatch(/^Texto principal sobre Fundo da loja: 1,\d:1 \(mínimo 4,5:1\)\.$/)
  })
})

describe('Ajustar contraste', () => {
  it('fixes every foreground and keeps the backgrounds', () => {
    const broken = { ...garagem, text: '#444444', buttonText: '#C62828', headerText: '#111111' }
    const fixed = adjustContrast(broken)
    expect(contrastIssues(fixed)).toEqual([])
    expect(fixed.ground).toBe(broken.ground)
    expect(fixed.button).toBe(broken.button)
  })
})

describe('Ajustar contraste with backgrounds that pull apart', () => {
  const split: StoreThemeColours = { ...claro, ground: '#000000', section: '#FFFFFF', surface: '#FFFFFF' }

  it('picks the direction that serves the most backgrounds, never white on white', () => {
    const fixed = adjustContrast(split)
    expect(fixed.text).not.toBe('#FFFFFF')
    for (const role of ['text', 'muted', 'link'] as const) {
      expect(contrast(fixed[role], '#000000')).toBeGreaterThanOrEqual(4.5)
      expect(contrast(fixed[role], '#FFFFFF')).toBeGreaterThanOrEqual(4.5)
    }
  })

  it('never leaves a pair worse than it was', () => {
    const before = contrastIssues(split)
    const after = contrastIssues(adjustContrast(split))
    expect(after.length).toBeLessThanOrEqual(before.length)
    for (const issue of after) {
      const was = before.find((entry) => entry.fg === issue.fg && entry.bg === issue.bg)
      expect(issue.ratio).toBeGreaterThanOrEqual(was?.ratio ?? 0)
    }
  })

  it('keeps the least bad end when no colour can pass', () => {
    // Needs 9:1 on both black and white: impossible; neither end may win by making both 1:1.
    const result = fixPair('#1B1D20', ['#000000', '#FFFFFF'], 9)
    expect(Math.min(contrast(result, '#000000'), contrast(result, '#FFFFFF'))).toBeGreaterThan(1.2)
  })

  it('still moves toward the dark side when the first background is light', () => {
    expect(contrast(fixPair('#AAAAAA', ['#FFFFFF', '#F5F4F0'], 4.5), '#FFFFFF')).toBeGreaterThanOrEqual(4.5)
  })
})

describe('changing a background', () => {
  it('re-picks the text the owner did not set', () => {
    const next = withColour(garagem, 'ground', '#FFFFFF', new Set())
    expect(contrast(next.text, next.ground)).toBeGreaterThanOrEqual(4.5)
  })

  it('keeps a text the owner set, and reports it', () => {
    const touched = new Set<ThemeRole>(['text'])
    const next = withColour(garagem, 'section', '#FFFFFF', touched)
    expect(next.text).toBe(garagem.text)
    expect(contrastIssues(next).some((issue) => issue.fg === 'text' && issue.bg === 'section')).toBe(true)
  })
})

describe('normalizeHex', () => {
  it.each([
    ['#abc', '#AABBCC'],
    ['d32f2f', '#D32F2F'],
    [' #0b0b0c ', '#0B0B0C'],
    ['red', null],
    ['#12345', null],
    ['url(x)', null],
  ])('reads %j as %j', (input, output) => {
    expect(normalizeHex(input)).toBe(output)
  })
})

describe('themeVariables', () => {
  it('is empty for Automática', () => {
    expect(themeVariables(undefined)).toEqual({})
  })

  it('maps the roles onto the shared tokens', () => {
    const variables = themeVariables({ preset: 'garagem', colours: garagem })
    expect(variables['--enc-ink']).toBe(garagem.text)
    expect(variables['--enc-primary']).toBe(garagem.button)
    expect(variables['--store-header-bg']).toBe(garagem.header)
    expect(variables['color-scheme']).toBe('dark')
  })

  const darkCustom: StoreThemeColours = adjustContrast({ ...garagem, ground: '#101820', section: '#16212C', surface: '#1D2A38' })
  const themes: [string, StoreThemeColours][] = [
    ...themePresets.map((preset) => [preset.name, preset.colours] as [string, StoreThemeColours]),
    ['dark custom', darkCustom],
    ['tan ground', adjustContrast({ ...claro, ground: '#D8C9A0', section: '#E3D6B4', surface: '#EFE6CC' })],
  ]

  it.each(themes)('%s: status text reaches 4.5:1 on ground, section and surface, and on its fill', (_name, colours) => {
    const variables = themeVariables({ preset: 'garagem', colours })
    const read = (token: string, fallback: string): string => variables[token] ?? fallback
    const tokens = [
      ['--enc-status-alert-text', '--enc-status-alert-fill', '#981418', '#FBE3E3'],
      ['--enc-status-ready-text', '--enc-status-ready-fill', '#145226', '#DFF1E3'],
      ['--enc-status-neutral-text', '--enc-status-neutral-fill', '#545860', '#F5F4F0'],
    ] as const
    for (const [text, fill, rootText, rootFill] of tokens) {
      const colour = read(text, rootText)
      for (const background of [colours.ground, colours.section, colours.surface]) {
        expect(contrast(colour, background), `${text} on ${background}`).toBeGreaterThanOrEqual(4.5)
      }
      // A badge draws the same text token on the matching fill token.
      expect(contrast(colour, read(fill, rootFill)), `${text} on its fill`).toBeGreaterThanOrEqual(4.5)
    }
  })

  it('leaves the root status colours alone on a light page where they already read', () => {
    const variables = themeVariables({ preset: 'claro', colours: claro })
    expect(variables['--enc-status-alert-text']).toBeUndefined()
    expect(variables['--enc-status-ready-text']).toBeUndefined()
  })

  it.each(themes)('%s: the focus ring reaches 3:1 on ground, section and surface', (_name, colours) => {
    const ring = themeVariables({ preset: 'garagem', colours })['--enc-accent'] as string
    for (const background of [colours.ground, colours.section, colours.surface]) {
      expect(contrast(ring, background)).toBeGreaterThanOrEqual(3)
    }
  })

  it('keeps the yellow ring on a dark ground and drops it on a light one', () => {
    expect(themeVariables({ preset: 'noite', colours: (presetFor('noite')?.colours as StoreThemeColours) })['--enc-accent']).toBe('#FFC800')
    expect(themeVariables({ preset: 'claro', colours: claro })['--enc-accent']).toBe(claro.text)
  })

  it('raises the control border share until it reaches 3:1 on a faint-text theme', () => {
    const faint = { ...claro, text: '#767676', muted: '#767676', link: '#1F4E8C' }
    const border = themeVariables({ preset: 'claro', colours: faint })['--enc-secondary-border'] as string
    const share = Number(/ (\d+)%,/.exec(border)?.[1])
    expect(share).toBeGreaterThan(45)
  })

  it('ignores a theme with anything but #RRGGBB in it', () => {
    expect(themeVariables({ preset: 'garagem', colours: { ...garagem, text: 'red;background:url(x)' } })).toEqual({})
  })
})
