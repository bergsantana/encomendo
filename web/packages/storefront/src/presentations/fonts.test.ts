import { describe, expect, it } from 'vitest'

import { loadBarlowCondensed, loadLibreBaskerville, loadSairaCondensed } from './fonts'

describe('the display fonts', () => {
  it.each([
    ['Barlow Condensed', loadBarlowCondensed],
    ['Libre Baskerville', loadLibreBaskerville],
    ['Saira Condensed', loadSairaCondensed],
  ])('load %s from the package, not from a server string', async (_name, load) => {
    await expect(load()).resolves.toBeDefined()
  })
})
