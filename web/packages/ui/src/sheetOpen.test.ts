import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h, ref } from 'vue'

import BaseDialog from './components/BaseDialog.vue'
import { useHoldSheet, useSheetOpen } from './sheetOpen'

/** probe mounts a component whose setup is the composable under test. */
const probe = (use: () => void) =>
  mount(
    defineComponent({
      setup() {
        use()
        return () => h('span')
      },
    }),
  )

/** reader is what the bottom navigation bar does: it only reads the signal. */
function reader() {
  let open!: ReturnType<typeof useSheetOpen>
  probe(() => {
    open = useSheetOpen()
  })
  return open
}

describe('useHoldSheet', () => {
  it('holds while active, follows the flag and lets go on unmount', async () => {
    const open = reader()
    const active = ref(false)
    const holder = probe(() => useHoldSheet(active))
    expect(open.value).toBe(false)

    active.value = true
    await holder.vm.$nextTick()
    expect(open.value).toBe(true)

    active.value = false
    await holder.vm.$nextTick()
    expect(open.value).toBe(false)

    active.value = true
    await holder.vm.$nextTick()
    holder.unmount()
    expect(open.value).toBe(false)
  })

  it('stays held until the last of two holders is gone', () => {
    const open = reader()
    const first = probe(() => useHoldSheet(true))
    const second = probe(() => useHoldSheet(true))
    expect(open.value).toBe(true)
    first.unmount()
    expect(open.value).toBe(true)
    second.unmount()
    expect(open.value).toBe(false)
  })
})

describe('BaseDialog', () => {
  it('holds the sheet signal while it is mounted', () => {
    const open = reader()
    const dialog = mount(BaseDialog, { props: { title: 'Título' }, slots: { default: 'corpo' } })
    expect(open.value).toBe(true)
    dialog.unmount()
    expect(open.value).toBe(false)
  })
})
