import type { PaletteColour } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import { motoStyles } from '../testkit'
import StyleCards from './StyleCards.vue'

/**
 * The web registry is empty until the styles are registered, so these tests
 * give it the keys the server sends in `motoStyles` except `motos_cruiser_2`,
 * which stands for a style the web does not know. `motos_cruiser_1` asks for
 * azul to prove the registry's own suggestion wins over the local one.
 */
vi.mock('@encomendo/storefront', async (original) => {
  const known: Record<string, { suggestedColour?: string }> = { motos_cruiser_1: { suggestedColour: 'azul' }, motos_sport: {} }
  return { ...(await original<object>()), presentationFor: (key: string | undefined) => (key === undefined ? undefined : known[key]) }
})

function cards(props: { presentationKey?: string; inUse?: string; colour?: PaletteColour; error?: string | null } = {}) {
  const updates: { key: string[]; colour: PaletteColour[] } = { key: [], colour: [] }
  const wrapper = mount(StyleCards, {
    props: {
      presentations: [...motoStyles, { key: 'motos_unheard_of', name: 'Futurista' }],
      inUse: props.inUse ?? '',
      presentationKey: props.presentationKey ?? '',
      colour: props.colour ?? 'grafite',
      error: props.error ?? null,
      'onUpdate:presentationKey': (key: string) => updates.key.push(key),
      'onUpdate:colour': (colour: PaletteColour) => updates.colour.push(colour),
    },
  })
  return { wrapper, updates }
}

const names = (wrapper: ReturnType<typeof cards>['wrapper']) => wrapper.findAll('label').map((label) => label.find('.card__name').text())

describe('StyleCards', () => {
  it('is a group named Estilo da página with Padrão first and only the styles the web knows', () => {
    const { wrapper } = cards()

    expect(wrapper.get('legend').text()).toBe('Estilo da página')
    expect(names(wrapper)).toEqual(['Padrão', 'Custom', 'Esportiva'])
    expect(wrapper.findAll('input[type=radio]')).toHaveLength(3)
    expect(wrapper.text()).toContain('Prévia com os seus itens. Salve para usar na loja.')
    // The hint describes the whole group.
    const hintId = wrapper.get('fieldset').attributes('aria-describedby')
    expect(wrapper.get(`#${hintId}`).text()).toContain('Salve para usar na loja.')
  })

  it('marks Padrão Em uso when the page has no style', () => {
    const { wrapper } = cards()

    const marked = wrapper.findAll('label').filter((label) => label.text().includes('Em uso'))
    expect(marked.map((label) => label.find('.card__name').text())).toEqual(['Padrão'])
  })

  it('marks the saved style Em uso, apart from the one drafted', () => {
    const { wrapper } = cards({ inUse: 'motos_sport', presentationKey: 'motos_cruiser_1' })

    const marked = wrapper.findAll('label').filter((label) => label.text().includes('Em uso'))
    expect(marked.map((label) => label.find('.card__name').text())).toEqual(['Esportiva'])
    const checked = wrapper.findAll('input').filter((input) => (input.element as HTMLInputElement).checked)
    expect(checked.map((input) => input.element.closest('label')?.textContent)).toEqual(['Custom'])
  })

  it('reads a style the web does not know as Padrão, in use and chosen', () => {
    const { wrapper } = cards({ inUse: 'motos_cruiser_2', presentationKey: 'motos_cruiser_2' })

    const marked = wrapper.findAll('label').filter((label) => label.text().includes('Em uso'))
    expect(marked.map((label) => label.find('.card__name').text())).toEqual(['Padrão'])
    expect((wrapper.findAll('input')[0]?.element as HTMLInputElement).checked).toBe(true)
  })

  it('clicking Padrão writes an empty key even when it already looks chosen for a style the web does not know', async () => {
    const { wrapper, updates } = cards({ inUse: 'motos_cruiser_2', presentationKey: 'motos_cruiser_2' })
    const padrao = wrapper.findAll('input')[0]
    expect((padrao?.element as HTMLInputElement).checked).toBe(true)

    // A real click on a checked radio fires no change event, only click.
    await padrao?.trigger('click')

    expect(updates.key).toEqual([''])
  })

  it('drafts the style that was chosen, and Padrão as an empty key', async () => {
    const { wrapper, updates } = cards({ presentationKey: 'motos_sport' })

    await wrapper.findAll('input')[1]?.setValue(true)
    await wrapper.findAll('input')[0]?.setValue(true)

    expect(updates.key).toEqual(['motos_cruiser_1', ''])
  })

  it('suggests Vinho for Esportiva when the colour is another, and changes nothing by itself', async () => {
    const { wrapper, updates } = cards({ presentationKey: 'motos_sport', colour: 'azul' })

    expect(wrapper.text()).toContain('Sugestão de cor para este estilo: Vinho.')
    expect(updates.colour).toEqual([])

    await wrapper.findAll('button').find((button) => button.text() === 'Usar Vinho')?.trigger('click')
    expect(updates.colour).toEqual(['vinho'])
    // Choosing the style never touched the colour either.
    await wrapper.findAll('input')[2]?.setValue(true)
    expect(updates.colour).toEqual(['vinho'])
  })

  it('stays quiet when the colour already is Vinho, for Padrão and for a style with no suggestion', async () => {
    const vinho = cards({ presentationKey: 'motos_sport', colour: 'vinho' })
    expect(vinho.wrapper.text()).not.toContain('Sugestão de cor')

    const padrao = cards({ presentationKey: '', colour: 'azul' })
    expect(padrao.wrapper.text()).not.toContain('Sugestão de cor')
  })

  it('prefers the registry entry\'s own suggestion', () => {
    const { wrapper } = cards({ presentationKey: 'motos_cruiser_1', colour: 'grafite' })

    expect(wrapper.text()).toContain('Sugestão de cor para este estilo: Azul.')
    expect(wrapper.text()).toContain('Usar Azul')
  })

  it('says what the server refused', () => {
    const { wrapper } = cards({ error: 'Escolha um estilo do modelo em uso.' })

    expect(wrapper.get('[role=alert]').text()).toBe('Escolha um estilo do modelo em uso.')
  })
})
