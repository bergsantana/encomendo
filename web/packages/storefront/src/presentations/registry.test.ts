// @vitest-environment node
import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

import { presentationKeys } from './keys'
import { presentationFor, styleRegistry } from './registry'

const goRegistry = readFileSync(new URL('../../../../../backend/internal/domain/portal/presentation.go', import.meta.url), 'utf8')

/** goKeys are the `PresentationKey = "…"` constants of the backend's registry. */
function goKeys(): string[] {
  return [...goRegistry.matchAll(/\bPresentationKey\s*=\s*"([a-z][a-z0-9_]*)"/g)].map((found) => found[1] ?? '')
}

describe('the style keys', () => {
  it('equal the keys of the backend registry', () => {
    expect(goKeys()).not.toHaveLength(0)
    expect(new Set(presentationKeys)).toEqual(new Set(goKeys()))
  })
})

describe('the style registry', () => {
  it('has an entry for every key the contract knows, and no other', () => {
    expect(new Set(styleRegistry.keys())).toEqual(new Set(presentationKeys))
  })

  it('keeps each entry under its own key', () => {
    for (const [key, entry] of styleRegistry) expect(entry.key).toBe(key)
  })

  it.each(['constructor', '__proto__', 'toString', 'hasOwnProperty', 'nope', 'MOTOS_SPORT', ''])('reads %j as Padrão', (key) => {
    expect(presentationFor(key)).toBeUndefined()
  })

  it('reads no key as Padrão', () => {
    expect(presentationFor(undefined)).toBeUndefined()
  })
})
