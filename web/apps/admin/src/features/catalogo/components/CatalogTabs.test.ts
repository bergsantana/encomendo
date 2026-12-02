import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import CatalogTabs from './CatalogTabs.vue'

const tabs = [
  { id: 'a', label: 'Alfa' },
  { id: 'b', label: 'Beta' },
  { id: 'c', label: 'Gama' },
]

function mounted(orientation?: 'horizontal' | 'vertical', selected = 'a') {
  const chosen: string[] = []
  const wrapper = mount(CatalogTabs, {
    props: { tabs, label: 'Seções', modelValue: selected, orientation, 'onUpdate:modelValue': (id: string) => chosen.push(id) },
    attachTo: document.body,
  })
  return { wrapper, chosen }
}

const press = (wrapper: ReturnType<typeof mounted>['wrapper'], index: number, key: string) => wrapper.findAll('[role=tab]')[index]?.trigger('keydown', { key })

describe('CatalogTabs', () => {
  it('is a horizontal tab list by default, with one tab in the Tab order', () => {
    const { wrapper } = mounted()

    expect(wrapper.get('[role=tablist]').attributes('aria-orientation')).toBe('horizontal')
    expect(wrapper.findAll('[role=tab]').map((tab) => tab.attributes('tabindex'))).toEqual(['0', '-1', '-1'])
    wrapper.unmount()
  })

  it('moves with ArrowRight and ArrowLeft, wrapping, and with Home and End', async () => {
    const { wrapper, chosen } = mounted('horizontal', 'c')

    await press(wrapper, 2, 'ArrowRight')
    await press(wrapper, 0, 'ArrowLeft')
    await press(wrapper, 1, 'Home')
    await press(wrapper, 1, 'End')
    expect(chosen).toEqual(['a', 'c', 'a', 'c'])
    wrapper.unmount()
  })

  it('ignores ArrowUp and ArrowDown when horizontal', async () => {
    const { wrapper, chosen } = mounted('horizontal')

    await press(wrapper, 0, 'ArrowDown')
    await press(wrapper, 0, 'ArrowUp')
    expect(chosen).toEqual([])
    wrapper.unmount()
  })

  it('says it is vertical and moves with ArrowDown and ArrowUp, wrapping', async () => {
    const { wrapper, chosen } = mounted('vertical', 'c')

    expect(wrapper.get('[role=tablist]').attributes('aria-orientation')).toBe('vertical')
    await press(wrapper, 2, 'ArrowDown')
    await press(wrapper, 0, 'ArrowUp')
    expect(chosen).toEqual(['a', 'c'])
    wrapper.unmount()
  })

  it('ignores ArrowLeft and ArrowRight when vertical', async () => {
    const { wrapper, chosen } = mounted('vertical')

    await press(wrapper, 0, 'ArrowRight')
    await press(wrapper, 0, 'ArrowLeft')
    expect(chosen).toEqual([])
    wrapper.unmount()
  })

  it('moves focus to the tab it selects', async () => {
    const { wrapper } = mounted('vertical')

    await press(wrapper, 0, 'ArrowDown')
    await wrapper.setProps({ modelValue: 'b' })
    await Promise.resolve()
    expect(document.activeElement?.id).toBe('tab-b')
    wrapper.unmount()
  })
})
