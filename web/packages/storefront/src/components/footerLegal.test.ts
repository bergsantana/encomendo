import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import StoreFooter from './StoreFooter.vue'

// The legal row of the store page's foot (ADR 0043, phase 4): "Privacidade" and
// "Preferências de privacidade", under the owner's footer or alone.
const footer = { brand: true, about: 'Oficina de motos.', social: [] }

describe('the footer\'s legal row', () => {
  it('is the last row of the owner\'s footer, with the link and the button', async () => {
    const wrapper = mount(StoreFooter, { props: { footer, name: 'Alta RPM', privacyHref: '/privacidade', preferences: true } })

    const row = wrapper.get('footer > nav[aria-label="Privacidade"]')
    expect(wrapper.get('footer').element.lastElementChild).toBe(row.element)
    expect(row.get('a').attributes('href')).toBe('/privacidade')
    expect(row.get('a').text()).toBe('Privacidade')
    await row.get('button').trigger('click')
    expect(wrapper.emitted('preferences')).toHaveLength(1)
    expect(wrapper.attributes('id')).toBe('rodape')
  })

  it('is a thin line of its own when the store has no footer, and takes no part in the section anchors', () => {
    const wrapper = mount(StoreFooter, { props: { name: 'Alta RPM', privacyHref: '/privacidade' } })

    expect(wrapper.classes()).toContain('store-footer--line')
    expect(wrapper.attributes('id')).toBeUndefined()
    expect(wrapper.attributes('data-edit-group')).toBeUndefined()
    expect(wrapper.findAll('a').map((link) => link.text())).toEqual(['Privacidade'])
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('is the line too when the footer has nothing to draw', () => {
    const wrapper = mount(StoreFooter, { props: { footer: { brand: false, social: [] }, name: 'Alta RPM', preferences: true } })

    expect(wrapper.classes()).toContain('store-footer--line')
    expect(wrapper.get('button').text()).toBe('Preferências de privacidade')
    expect(wrapper.find('a').exists()).toBe(false)
  })

  it('draws nothing without a footer, a link or a button', () => {
    expect(mount(StoreFooter, { props: { name: 'Alta RPM' } }).find('footer').exists()).toBe(false)
  })

  it('refuses a link that leaves the store\'s own host', () => {
    const wrapper = mount(StoreFooter, { props: { name: 'Alta RPM', privacyHref: '//evil.example/privacidade' } })

    expect(wrapper.find('footer').exists()).toBe(false)
  })

  it('says "privacy" on a plain click and lets a modified click follow the link', async () => {
    const wrapper = mount(StoreFooter, { props: { name: 'Alta RPM', privacyHref: '/privacidade' } })
    const anchor = wrapper.get('a')

    // jsdom cannot navigate: the listener only keeps the followed click quiet.
    anchor.element.addEventListener('click', (event) => event.preventDefault())
    await anchor.trigger('click')
    await anchor.trigger('click', { ctrlKey: true })

    expect(wrapper.emitted('privacy')).toHaveLength(1)
  })
})
