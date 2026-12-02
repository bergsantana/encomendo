// @vitest-environment node
import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

import { stripIcons } from '../../appearance/targets'
import { stripIconComponents } from './stripIcons'

const goSource = readFileSync(new URL('../../../../../../backend/internal/domain/portal/strip.go', import.meta.url), 'utf8')
/** goIcons are the `StripIcon = "…"` constants of the backend's strip. */
const goIcons = [...goSource.matchAll(/\bStripIcon\s*=\s*"([a-z]+)"/g)].map((found) => found[1] ?? '')

describe('the strip icons', () => {
  it('has a Tabler icon for each name in the list, no more', () => {
    expect(new Set(Object.keys(stripIconComponents))).toEqual(new Set(stripIcons.map((entry) => entry.icon)))
  })

  it('equals the backend\'s list', () => {
    expect(goIcons).not.toHaveLength(0)
    expect(new Set(goIcons)).toEqual(new Set(stripIcons.map((entry) => entry.icon)))
  })
})
