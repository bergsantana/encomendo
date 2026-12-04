import { effectScope, nextTick, ref } from 'vue'
import { afterEach, describe, expect, it } from 'vitest'

import { useScrollClearance } from './useElementHeight'

// The measuring notice must never hide a focused field (a phone's keyboard leaves
// little room): the page's scroller gets a scroll-padding-bottom as tall as the
// notice, so the browser's own scroll to a focused input stops above it.

afterEach(() => document.documentElement.style.removeProperty('scroll-padding-bottom'))

describe('the room kept above the notice', () => {
  it('follows the notice\'s height, with a small gap, and goes when the notice does', async () => {
    const height = ref(0)
    const scope = effectScope()
    scope.run(() => useScrollClearance(height))
    expect(document.documentElement.style.scrollPaddingBottom).toBe('')

    height.value = 180
    await nextTick()
    expect(document.documentElement.style.scrollPaddingBottom).toBe('188px')

    height.value = 0
    await nextTick()
    expect(document.documentElement.style.scrollPaddingBottom).toBe('')
    scope.stop()
  })
})
