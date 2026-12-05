// @vitest-environment node
import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

const tokens = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8')

/** rule returns the declarations of the first rule whose selector is exactly `selector`. */
function rule(selector: string): string {
  const found = new RegExp(`(?:^|\\})\\s*${selector.replace(/[.[\]()]/g, '\\$&')}\\s*\\{([^}]*)\\}`, 'm').exec(tokens)
  if (found?.[1] === undefined) throw new Error(`no rule for ${selector}`)
  return found[1]
}

/** block returns the body of the first `@media (query) { ... }` block, matching braces. */
function media(query: string): string {
  const open = tokens.indexOf(`@media (${query}) {`)
  if (open === -1) throw new Error(`no @media (${query})`)
  const from = tokens.indexOf('{', open)
  let depth = 0
  for (let i = from; i < tokens.length; i++) {
    if (tokens[i] === '{') depth++
    if (tokens[i] === '}' && --depth === 0) return tokens.slice(from + 1, i)
  }
  throw new Error(`unclosed @media (${query})`)
}

/** inside returns the declarations of the rule for `selector` within `css`. */
function ruleIn(css: string, selector: string): string {
  const found = new RegExp(`(?:^|\\})\\s*${selector.replace(/[.[\]()]/g, '\\$&')}\\s*\\{([^}]*)\\}`, 'm').exec(css)
  if (found?.[1] === undefined) throw new Error(`no rule for ${selector} in the block`)
  return found[1]
}

describe('workshop sizes (docs/product, Receber itens)', () => {
  const phoneAndTablet = media('max-width: 1023px')

  it('sets 18 px text and 56 px targets on .enc-workshop, at phone and tablet widths', () => {
    const declarations = ruleIn(phoneAndTablet, '.enc-workshop')
    expect(declarations).toContain('font-size: 18px')
    expect(declarations).toContain('--enc-body-size: 18px')
    expect(declarations).toContain('--enc-control-height: 56px')
  })

  it('makes the primary button 64 px, and only under .enc-workshop at phone and tablet widths', () => {
    expect(ruleIn(phoneAndTablet, '.enc-workshop .enc-button.enc-button--primary')).toContain('height: var(--enc-primary-height)')
    expect(ruleIn(phoneAndTablet, '.enc-workshop')).toContain('--enc-primary-height: 64px')
  })

  it('gives the workshop tier a title and section steps that stay clear of its 18 px text', () => {
    const workshop = ruleIn(phoneAndTablet, '.enc-workshop')
    expect(workshop).toContain('--enc-text-page: 32px')
    expect(workshop).toContain('--enc-text-section: 22px')
  })

  it('applies nothing of .enc-workshop outside the 1023 px query, except the Tudo certo / Com defeito pair', () => {
    const outside = tokens.replace(phoneAndTablet, '')
    expect(outside).not.toMatch(/\.enc-workshop\s*\{/)
    expect(outside).not.toMatch(/\.enc-workshop \.enc-button\.enc-button--primary/)
    const selectors = [...outside.matchAll(/\.enc-workshop[^{]*(?=\{)/g)].map((found) => found[0].trim())
    expect(selectors).toEqual(['.enc-workshop .enc-button.enc-check-pair'])
  })

  it('keeps the Tudo certo / Com defeito pair 48 px tall and bold on a desktop', () => {
    const desktop = media('min-width: 1024px')
    const declarations = ruleIn(desktop, '.enc-workshop .enc-button.enc-check-pair')
    expect(declarations).toContain('height: 48px')
    expect(declarations).toContain('font-weight: 600')
  })

  it('gives the admin v2 38 px controls and keeps the store tier as it was', () => {
    expect(rule('.enc-density-admin')).toContain('--enc-control-height: 38px')
    expect(rule('.enc-density-store')).toContain('--enc-control-height: 48px')
  })
})

describe('spacing, type and link tokens (admin foundation)', () => {
  it('has a 4 px spacing scale with the six steps the screens use', () => {
    const root = rule(':root')
    for (const [step, size] of [[1, 4], [2, 8], [3, 12], [4, 16], [5, 24], [6, 32]] as const) {
      expect(root).toContain(`--enc-space-${step}: ${size}px`)
    }
  })

  it('names the page, section and stat sizes, and shrinks the page title on a phone', () => {
    const root = rule(':root')
    expect(root).toContain('--enc-text-page: 32px')
    expect(root).toContain('--enc-text-section: 19px')
    expect(root).toContain('--enc-text-stat: 28px')
    expect(root).toContain('--enc-text-display: 36px')
    expect(tokens).toMatch(/@media \(max-width: 640px\)[\s\S]*--enc-text-page: 24px/)
  })

  it('draws every admin link in ink, underlined, so the browser blue never shows', () => {
    const declarations = rule('.enc-density-admin a')
    expect(declarations).toContain('color: var(--enc-ink)')
    expect(declarations).toContain('text-decoration: underline')
  })

  it('gives a link in a phone card a 44 px target', () => {
    expect(tokens).toMatch(/table\.enc-cards tbody td a \{[^}]*min-height: 44px/)
  })

  it('has a compact row variant of the cards, with explicit modifier classes and no :has()', () => {
    expect(tokens).not.toContain(':has(')
    expect(tokens).toMatch(/table\.enc-cards--rows tbody tr \{[^}]*flex-wrap: wrap[^}]*gap: 4px 16px/)
    expect(tokens).toMatch(/table\.enc-cards--rows tbody \.enc-cards__title \{[^}]*order: 1[^}]*flex: 0 0 100%/)
    expect(tokens).toMatch(/table\.enc-cards--aside tbody \.enc-cards__title \{[^}]*flex: 1 1 auto/)
    expect(tokens).toMatch(/td\.enc-cards__aside \{[^}]*order: 2[^}]*flex: 0 0 auto[^}]*margin-left: auto/)
    expect(tokens).toMatch(/td\.enc-cards__line \{[^}]*order: 3[^}]*flex: 0 0 100%/)
    expect(tokens).toMatch(/td\.enc-cards__actions \{[^}]*order: 5[^}]*flex: 0 0 100%/)
  })

  it('draws a meta cell as an inline caption and value, the caption in secondary 12 px', () => {
    expect(tokens).toMatch(/td\.enc-cards__meta \{[^}]*display: inline-flex[^}]*align-items: baseline[^}]*gap: 4px[^}]*order: 4[^}]*flex: 0 0 auto/)
    expect(tokens).toMatch(/td\.enc-cards__meta\[data-label\]::before \{[^}]*display: inline[^}]*color: var\(--enc-ink-secondary\)[^}]*font-size: 12px/)
  })

  it('hides a caption visually, never with display: none, on a line cell, an aside cell and a lone actions cell', () => {
    for (const selector of ['td.enc-cards__line[data-label]::before', 'td.enc-cards__aside[data-label]::before', 'td.enc-cards__actions[data-label]::before']) {
      const found = new RegExp(`${selector.replace(/[.[\]]/g, '\\$&')}(?:,[^{]*)? \\{([^}]*)\\}`).exec(tokens)
      expect(found?.[1], selector).toBeDefined()
      expect(found?.[1]).toContain('clip-path: inset(50%)')
      expect(found?.[1]).toContain('width: 1px')
      expect(found?.[1]).not.toContain('display: none')
    }
  })

  it('turns motion off for people who ask for less of it', () => {
    expect(tokens).toMatch(/prefers-reduced-motion: reduce\)[\s\S]*--enc-duration: 0ms/)
  })

  it('keeps hover and pressed fills to greys, never a status colour', () => {
    const root = rule(':root')
    expect(root).toContain('--enc-hover: #eceae4')
    expect(root).toContain('--enc-pressed: #e3e1da')
  })
})

describe('polish rules (admin)', () => {
  it('draws native radios and checkboxes in graphite, not the browser blue', () => {
    expect(tokens).toMatch(/\.enc-density-admin input\[type='checkbox'\],\s*\.enc-density-admin input\[type='radio'\] \{\s*accent-color: var\(--enc-ink\)/)
  })

  it('greys an unselected tab under the pointer, and keeps the selected one to its underline', () => {
    expect(tokens).toMatch(/\.enc-density-admin \[role='tab'\]:not\(\[aria-selected='true'\]\):hover:not\(:disabled\) \{\s*background: var\(--enc-hover\)/)
  })
})

describe('native controls draw in the system colours', () => {
  it('tints the store checkboxes and radios with the tenant brand, falling back to graphite', () => {
    expect(rule(".enc-density-store input[type='checkbox'],\\s*.enc-density-store input[type='radio']")).toContain(
      'accent-color: var(--enc-brand, var(--enc-ink))',
    )
  })

  it('redraws the admin search clear button as a graphite cross that stays visible and at least 20 px', () => {
    const declarations = rule(".enc-density-admin input[type='search']::-webkit-search-cancel-button")
    expect(declarations).toContain('background: var(--enc-ink)')
    expect(declarations).toContain('width: 20px')
    expect(declarations).toContain('height: 20px')
    expect(declarations).not.toMatch(/display:\s*none|visibility:\s*hidden|opacity:\s*0/)
    expect(tokens).toMatch(/@media \(max-width: 640px\)[\s\S]*::-webkit-search-cancel-button \{\s*width: 28px/)
  })
})

describe('whole-row targets (enc-rows-linked)', () => {
  it('anchors the row so the link cover can fill it, and gives it a pointer', () => {
    expect(tokens).toMatch(/table\.enc-rows-linked tbody tr \{[^}]*position: relative[^}]*cursor: pointer/)
  })

  it('fills the row with the hover grey on a desktop pointer only, never on a phone card', () => {
    expect(tokens).toMatch(/@media \(hover: hover\) and \(min-width: 641px\) \{\s*table\.enc-rows-linked tbody tr:hover \{\s*background: var\(--enc-hover\)/)
    expect(tokens.match(/enc-rows-linked tbody tr:hover/g)).toHaveLength(1)
  })

  it('covers the row with the link overlay, so a click anywhere opens it', () => {
    expect(rule('.enc-row-link::after')).toMatch(/content: ''[\s\S]*position: absolute[\s\S]*inset: 0/)
  })

  it('lifts every other control of the row above the cover', () => {
    const lifted = rule('table.enc-rows-linked tbody tr :is(a, button, input, select, label):not(.enc-row-link)')
    expect(lifted).toContain('position: relative')
    expect(lifted).toContain('z-index: 1')
  })

  it('draws the focus ring around the whole row, not the link text', () => {
    expect(rule('.enc-row-link:focus-visible')).toContain('outline: none')
    const ring = rule('.enc-row-link:focus-visible::after')
    expect(ring).toContain('outline: 2px solid var(--enc-accent)')
    expect(ring).toContain('outline-offset: -2px')
    expect(ring).toContain('border-radius: var(--enc-radius-card)')
  })
})
