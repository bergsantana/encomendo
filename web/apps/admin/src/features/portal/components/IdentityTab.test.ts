import type { PaletteColour } from '@encomendo/api'
import { themePresets, themeRoles } from '@encomendo/storefront'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import { contrastIssues } from '@encomendo/storefront'
import { motoStyles, motosPage, page, propOf } from '../testkit'
import { type ThemeDraft, themeDraft } from '../form'
import IdentityTab from './IdentityTab.vue'

// The web registry is empty until the styles are registered; Esportiva must have a card to suggest Vinho.
vi.mock('@encomendo/storefront', async (original) => ({
  ...(await original<object>()),
  presentationFor: (key: string | undefined) => (key === 'motos_sport' ? {} : undefined),
}))

function identity(overrides: Record<string, unknown> = {}) {
  const emitted: Record<string, unknown[]> = {}
  const wrapper: ReturnType<typeof mount> = mount(IdentityTab, {
    attachTo: document.body,
    props: {
      storefront: motosPage({ presentationKey: undefined, hero: undefined }),
      uploading: null,
      photoError: null,
      busy: false,
      presentations: motoStyles,
      issues: {},
      colour: 'grafite' as PaletteColour,
      presentationKey: '',
      theme: themeDraft(page()),
      'onUpdate:colour': (value: PaletteColour) => void wrapper.setProps({ colour: value }),
      'onUpdate:theme': (value: ThemeDraft) => void wrapper.setProps({ theme: value }),
      onSave: () => (emitted.save = [...(emitted.save ?? []), true]),
      onUpload: (...args: unknown[]) => (emitted.upload = [...(emitted.upload ?? []), args]),
      ...overrides,
    },
  })
  return { wrapper, emitted }
}

const preset = (key: string) => {
  const found = themePresets.find((entry) => entry.key === key)
  if (found === undefined) throw new Error(`no preset ${key}`)
  return found
}

/** card finds the radio of one "Cores da loja" card by the name it opens with. */
function card(wrapper: ReturnType<typeof identity>['wrapper'], name: string) {
  const found = wrapper.findAll('.theme label.card').find((label) => label.text().startsWith(name))
  if (found === undefined) throw new Error(`no card ${name}`)
  return found.get('input')
}

describe('IdentityTab', () => {
  it('orders Estilo da página, its Arquivo de estilo, Logo, Cor da loja and Cores da loja, with one Salvar', () => {
    const { wrapper } = identity()

    const legends = wrapper.findAll('legend').map((heading) => heading.text())
    expect(legends).toEqual(['Estilo da página', 'Arquivo de estilo', 'Logo', 'Cor da loja', 'Cores da loja'])
    expect(wrapper.findAll('button').filter((button) => button.text() === 'Salvar')).toHaveLength(1)
  })

  it('asks to import and export the style from the appearance group, never submitting the form', async () => {
    const { wrapper } = identity()
    const named = (name: string) => wrapper.findAll('button').find((candidate) => candidate.text() === name)

    await named('Importar estilo')?.trigger('click')
    await named('Exportar estilo')?.trigger('click')

    expect(wrapper.emitted('importStyle')).toHaveLength(1)
    expect(wrapper.emitted('exportStyle')).toHaveLength(1)
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('shows the server\'s refusal of the style, with Padrão in use', () => {
    const { wrapper } = identity({ issues: { presentationKey: 'Escolha um estilo do modelo em uso.' } })

    expect(wrapper.text()).toContain('Escolha um estilo do modelo em uso.')
    expect(wrapper.text()).toContain('Em uso')
  })

  it('saves with the one button', async () => {
    const { wrapper, emitted } = identity()

    await wrapper.get('form').trigger('submit')

    expect(emitted.save).toEqual([true])
  })

  it('sends the logo up through its slot', async () => {
    const { wrapper, emitted } = identity()
    const input = wrapper.get('input[type=file]')
    const file = new File(['x'], 'logo.png', { type: 'image/png' })
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })

    await input.trigger('change')

    expect(emitted.upload).toEqual([['logo', file]])
  })

  it('moves focus to the colour now in use when "Usar Vinho" removes itself', async () => {
    const { wrapper } = identity({ presentationKey: 'motos_sport', colour: 'azul' })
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

describe('Cores da loja', () => {
  it('starts on Automática, which says what it does, and offers the five combinations in words, Claro or Escuro', () => {
    const { wrapper } = identity()

    const cards = wrapper.findAll('.theme label.card').map((label) => label.text())
    expect(cards).toEqual([
      'AutomáticaUsa o estilo e a Cor da loja.',
      'ClaroClaro',
      'AreiaClaro',
      'OceanoClaro',
      'NoiteEscuro',
      'GaragemEscuro',
    ])
    expect((card(wrapper, 'Automática').element as HTMLInputElement).checked).toBe(true)
  })

  it('copies the colours of the combination picked, and goes back to Automática', async () => {
    const { wrapper } = identity()

    await card(wrapper, 'Garagem').setValue(true)
    expect(propOf<ThemeDraft>(wrapper, 'theme')).toEqual({ preset: 'garagem', colours: preset('garagem').colours, touched: [] })
    expect((card(wrapper, 'Garagem').element as HTMLInputElement).checked).toBe(true)

    await card(wrapper, 'Automática').setValue(true)
    expect((propOf<ThemeDraft>(wrapper, 'theme')).preset).toBe('')
  })

  it('keeps the thirteen roles behind "Personalizar cores", closed, and asks for a combination first while Automática', async () => {
    const { wrapper } = identity()
    const details = wrapper.get('details')

    expect(details.attributes('open')).toBeUndefined()
    expect(details.get('summary').text()).toBe('Personalizar cores')
    expect(details.text()).toContain('Escolha uma combinação acima para ajustar as cores.')
    expect(wrapper.findAll('details label').length).toBe(0)

    await card(wrapper, 'Noite').setValue(true)

    expect(wrapper.findAll('details .colour__label').map((label) => label.text())).toEqual(themeRoles.map((entry) => entry.label))
    expect(wrapper.findAll('details input[type=color]')).toHaveLength(13)
  })

  it('takes a typed code as a colour once it is whole, in either case, and says so when it is not', async () => {
    const { wrapper } = identity({ theme: { preset: 'claro', colours: preset('claro').colours, touched: [] } })
    const field = wrapper.get<HTMLInputElement>('input[id]:not([type=color])[maxlength="7"]')

    await field.setValue('#12')
    expect(wrapper.text()).toContain('Confira a cor. Use o formato #RRGGBB.')
    expect((propOf<ThemeDraft>(wrapper, 'theme')).colours.ground).toBe(preset('claro').colours.ground)

    await field.setValue('abc123')
    expect(wrapper.text()).not.toContain('Confira a cor.')
    expect((propOf<ThemeDraft>(wrapper, 'theme')).colours.ground).toBe('#ABC123')
  })

  it('re-picks the text on a ground the owner changes, but not a role the owner set by hand', async () => {
    const { wrapper } = identity({ theme: { preset: 'claro', colours: preset('claro').colours, touched: ['link'] } })
    const ground = wrapper.get<HTMLInputElement>('input[id]:not([type=color])[maxlength="7"]')

    await ground.setValue('#101010')

    const next = propOf<ThemeDraft>(wrapper, 'theme')
    expect(next.colours.ground).toBe('#101010')
    expect(next.colours.text).not.toBe(preset('claro').colours.text)
    expect(next.colours.link).toBe(preset('claro').colours.link)
    expect(next.touched).toEqual(['link', 'ground'])
  })

  it('names each pair that fails, with an icon and words, outside the closed details, and "Ajustar contraste" fixes them', async () => {
    const broken = { ...preset('claro').colours, text: '#F5F4F0', buttonText: '#D32F2F', button: '#D32F2F' }
    const { wrapper } = identity({ theme: { preset: 'claro', colours: broken, touched: ['text'] } })

    const issues = wrapper.get('.issues')
    expect(issues.get('svg').attributes('aria-hidden')).toBe('true')
    expect(issues.text()).toContain('Estas cores ficam difíceis de ler:')
    expect(issues.text()).toMatch(/Texto principal sobre Fundo da loja: \d,\d:1 \(mínimo 4,5:1\)\./)
    expect(issues.text()).toMatch(/Texto dos botões sobre Fundo dos botões: 1,0:1 \(mínimo 4,5:1\)\./)
    expect(wrapper.get('details').attributes('open')).toBeUndefined()

    await wrapper.findAll('button').find((button) => button.text() === 'Ajustar contraste')?.trigger('click')

    expect(contrastIssues((propOf<ThemeDraft>(wrapper, 'theme')).colours)).toEqual([])
    expect(wrapper.find('.issues').exists()).toBe(false)
  })

  it('lists a contrast message only the server knew', () => {
    const { wrapper } = identity({
      theme: { preset: 'claro', colours: preset('claro').colours, touched: [] },
      issues: { 'theme.colours.accent': 'Destaque sobre Fundo da loja: 2,0:1 (mínimo 3,0:1).' },
    })

    expect(wrapper.get('.issues').text()).toContain('Destaque sobre Fundo da loja: 2,0:1 (mínimo 3,0:1).')
  })
})
