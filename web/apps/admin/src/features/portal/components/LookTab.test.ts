import type { PaletteColour } from '@encomendo/api'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import type { HeroDraft } from '../form'
import { genericWords, motoField, motoStyles, motoWords, motosPage, page } from '../testkit'
import LookTab from './LookTab.vue'

// The web registry is empty until the styles are registered; Esportiva must have a card to suggest Vinho.
vi.mock('@encomendo/storefront', async (original) => ({
  ...(await original<object>()),
  presentationFor: (key: string | undefined) => (key === 'motos_sport' ? {} : undefined),
}))

function look(overrides: Record<string, unknown> = {}) {
  const emitted: Record<string, unknown[]> = {}
  const wrapper: ReturnType<typeof mount> = mount(LookTab, {
    attachTo: document.body,
    props: {
      storefront: motosPage({ presentationKey: undefined, hero: undefined }),
      uploading: null,
      photoError: null,
      busy: false,
      presentations: motoStyles,
      sections: { kits: true, build: true, tracking: true, filterAttributeId: '' },
      attributes: [],
      words: motoWords,
      issues: {},
      storeName: 'Alta RPM',
      colour: 'grafite' as PaletteColour,
      presentationKey: '',
      hero: { title: '', text: '', cta: '', focal: null } satisfies HeroDraft,
      'onUpdate:colour': (value: PaletteColour) => void wrapper.setProps({ colour: value }),
      onSave: () => (emitted.save = [...(emitted.save ?? []), true]),
      ...overrides,
    },
  })
  return { wrapper, emitted }
}

describe('LookTab', () => {
  it('orders Estilo da página, Cor da loja, the photos and Capa, with one Salvar', () => {
    const { wrapper } = look()

    const legends = wrapper.findAll('legend, h2').map((heading) => heading.text())
    expect(legends).toEqual(['Estilo da página', 'Cor da loja', 'Logo', 'Foto de capa', 'Capa'])
    expect(wrapper.findAll('button').filter((button) => button.text() === 'Salvar')).toHaveLength(1)
  })

  it('shows the framing only with a cover photo, and on the photo as saved', () => {
    expect(look().wrapper.text()).not.toContain('Enquadramento da foto de capa')

    const { wrapper } = look({ storefront: page({ cover: { url: 'http://storage.test/photo/cover', expiresAt: '2026-12-02T12:00:00Z' } }) })
    expect(wrapper.text()).toContain('Enquadramento da foto de capa')
    expect(wrapper.get('.framing img').attributes('src')).toBe('http://storage.test/photo/cover')
  })

  it('offers the drafted filter\'s question as the hero button, in the Modelo\'s words', () => {
    const { wrapper } = look({ attributes: [motoField], sections: { kits: false, build: true, tracking: true, filterAttributeId: motoField.id } })

    expect(wrapper.findAll('option').map((option) => option.text())).toEqual(['Sem botão', 'Monte o seu', 'Qual a sua moto?'])
  })

  it('asks "Qual {campo}?" for a field that is not the Modelo\'s own', () => {
    const { wrapper } = look({ words: genericWords, attributes: [{ ...motoField, name: 'Cor' }], sections: { kits: true, build: true, tracking: true, filterAttributeId: motoField.id } })

    expect(wrapper.findAll('option').map((option) => option.text())).toContain('Qual Cor?')
  })

  it('shows the server\'s refusal of the style, with Padrão in use', () => {
    const { wrapper } = look({ issues: { presentationKey: 'Escolha um estilo do modelo em uso.' } })

    expect(wrapper.text()).toContain('Escolha um estilo do modelo em uso.')
    expect(wrapper.text()).toContain('Em uso')
  })

  it('saves with the one button', async () => {
    const { wrapper, emitted } = look()

    await wrapper.get('form').trigger('submit')

    expect(emitted.save).toEqual([true])
  })

  it('fills the placeholders with the store name', () => {
    const { wrapper } = look()

    expect(wrapper.find('input[placeholder="Alta RPM"]').exists()).toBe(true)
  })

  it('moves focus to the colour now in use when "Usar Vinho" removes itself', async () => {
    const { wrapper } = look({ presentationKey: 'motos_sport', colour: 'azul' })
    const use = wrapper.findAll('button').find((button) => button.text() === 'Usar Vinho')
    use?.element.focus()

    await use?.trigger('click')
    await flushPromises()

    expect(wrapper.findAll('button').some((button) => button.text() === 'Usar Vinho')).toBe(false)
    const focused = document.activeElement
    expect(focused).toBeInstanceOf(HTMLInputElement)
    expect((focused as HTMLInputElement).checked).toBe(true)
    expect(focused?.closest('label')?.textContent).toContain('Vinho')
    expect(focused?.closest('fieldset')?.querySelector('legend')?.textContent).toBe('Cor da loja')
    wrapper.unmount()
  })
})
