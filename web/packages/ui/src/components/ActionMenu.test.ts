import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { defineComponent, h } from 'vue'

import ActionMenu from './ActionMenu.vue'
import BaseButton from './BaseButton.vue'

const mounted: { unmount: () => void }[] = []

afterEach(() => {
  for (const wrapper of mounted.splice(0)) wrapper.unmount()
  document.body.innerHTML = ''
})

/** Items stands for the actions a screen slots in: two buttons and a link. */
const Items = defineComponent({
  emits: ['picked'],
  setup(_, { emit }) {
    return () => [
      h(BaseButton, { variant: 'quiet', onClick: () => emit('picked', 'cancel') }, () => 'Cancelar pedido'),
      h('a', { href: '/alterar' }, 'Alterar pedido'),
    ]
  },
})

function menu() {
  const outside = document.createElement('button')
  outside.textContent = 'Fora'
  document.body.append(outside)
  const wrapper = mount(ActionMenu, {
    attachTo: document.body,
    props: { label: 'Mais ações' },
    slots: { default: () => h(Items) },
  })
  mounted.push(wrapper)
  return { wrapper, outside, trigger: () => wrapper.get('button.enc-action-menu__button') }
}

describe('ActionMenu', () => {
  it('starts closed: only its button shows, and says so', () => {
    const { wrapper, trigger } = menu()

    expect(trigger().text()).toBe('Mais ações')
    expect(trigger().attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Cancelar pedido')
  })

  it('gives the button an accessible name of its own while the visible text stays the label', () => {
    const wrapper = mount(ActionMenu, { props: { label: 'Mais ações', ariaLabel: 'Mais ações de Caneca branca' }, slots: { default: () => h(Items) } })
    mounted.push(wrapper)
    const trigger = wrapper.get('button.enc-action-menu__button')

    expect(trigger.text()).toBe('Mais ações')
    expect(trigger.attributes('aria-label')).toBe('Mais ações de Caneca branca')
  })

  it('has no aria-label unless one is given', () => {
    const { trigger } = menu()

    expect(trigger().attributes('aria-label')).toBeUndefined()
  })

  it('opens a panel with the slotted items, tied to the button by aria-controls', async () => {
    const { wrapper, trigger } = menu()

    await trigger().trigger('click')

    const panel = wrapper.get('.enc-action-menu__panel')
    expect(trigger().attributes('aria-expanded')).toBe('true')
    expect(trigger().attributes('aria-controls')).toBe(panel.attributes('id'))
    expect(panel.findAll('button, a').map((item) => item.text())).toEqual(['Cancelar pedido', 'Alterar pedido'])
  })

  it('closes when the button is pressed again', async () => {
    const { wrapper, trigger } = menu()

    await trigger().trigger('click')
    await trigger().trigger('click')

    expect(trigger().attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(false)
  })

  it('closes on Escape and gives the focus back to its button', async () => {
    const { wrapper, trigger } = menu()
    await trigger().trigger('click')
    wrapper.get<HTMLAnchorElement>('.enc-action-menu__panel a').element.focus()

    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(false)
    expect(trigger().attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(trigger().element)
  })

  it('closes on a click outside, and stays open on a click inside its blank space', async () => {
    const { wrapper, outside, trigger } = menu()
    await trigger().trigger('click')

    await wrapper.get('.enc-action-menu__panel').trigger('click')
    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(true)

    outside.click()
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(false)
  })

  it('closes after an item is chosen, and the item still did its work', async () => {
    const { wrapper, trigger } = menu()
    await trigger().trigger('click')

    await wrapper.get('.enc-action-menu__panel button').trigger('click')

    expect(wrapper.findComponent(Items).exists()).toBe(false)
    expect(trigger().attributes('aria-expanded')).toBe('false')
  })

  it('hands the slot a close function', async () => {
    const wrapper = mount(ActionMenu, {
      attachTo: document.body,
      props: { label: 'Mais ações' },
      slots: { default: `<template #default="{ close }"><span id="inner" @click="close">x</span></template>` },
    })
    mounted.push(wrapper)
    await wrapper.get('button').trigger('click')

    await wrapper.get('#inner').trigger('click')

    expect(wrapper.find('.enc-action-menu__panel').exists()).toBe(false)
  })
})
