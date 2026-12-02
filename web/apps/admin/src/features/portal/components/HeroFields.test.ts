import type { SectionState } from '@encomendo/storefront'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { HeroDraft, Issues } from '../form'
import HeroFields from './HeroFields.vue'

const empty: HeroDraft = { title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false }
const buttonOn: HeroDraft = { ...empty, cta: 'kits' }

interface Options {
  hero?: HeroDraft
  state?: Partial<SectionState>
  fitQuestion?: string | null
  issues?: Issues
  onPhoto?: boolean
}

function fields(options: Options = {}) {
  const updates: HeroDraft[] = []
  const state: SectionState = { sections: { kits: true, build: true, tracking: true }, about: false, footer: false, fit: false, ...options.state }
  const wrapper = mount(HeroFields, {
    props: {
      hero: options.hero ?? empty,
      issues: options.issues ?? {},
      state,
      fitQuestion: options.fitQuestion ?? null,
      fitFallback: 'Qual a sua moto?',
      storeName: 'Alta RPM',
      description: 'Peças para a sua moto',
      onPhoto: options.onPhoto ?? false,
      'onUpdate:hero': (hero: HeroDraft) => updates.push(hero),
    },
  })
  return { wrapper, updates }
}

type Wrapper = ReturnType<typeof fields>['wrapper']
const optionLabels = (wrapper: Wrapper) => wrapper.findAll('option').map((option) => option.text())
const labels = (wrapper: Wrapper) => wrapper.findAll('label').map((label) => label.text())
const check = (wrapper: Wrapper, label: string) => {
  const found = wrapper.findAll('label').find((candidate) => candidate.text() === label)
  if (found === undefined) throw new Error(`no ${label}`)
  return found.get('input')
}

describe('HeroFields', () => {
  it('has the title and the text with the store\'s own words as placeholders, and the button as a switch', () => {
    const { wrapper } = fields()

    expect(wrapper.findAll('h2').map((heading) => heading.text())).toEqual(['Texto e botão', 'Leitura do texto'])
    expect(wrapper.find('input[placeholder="Alta RPM"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="Peças para a sua moto"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Até 60 caracteres. Vazio: o nome da loja.')
    expect(wrapper.text()).toContain('Até 160 caracteres. Vazio: a descrição da loja.')
    expect(labels(wrapper)).toEqual(['Título', 'Texto', 'Mostrar botão', 'Escurecer a foto', 'Fundo sólido atrás do texto'])
    expect((check(wrapper, 'Mostrar botão').element as HTMLInputElement).checked).toBe(false)
  })

  it('shows the destination and the words of the button once it is on, with the destination\'s words as the placeholder', () => {
    const { wrapper } = fields({ hero: buttonOn })

    expect(labels(wrapper)).toContain('Leva para')
    expect(labels(wrapper)).toContain('Texto do botão')
    expect(wrapper.find('input[placeholder="Ver kits prontos"]').exists()).toBe(true)
  })

  it('offers the destinations that are available, and the fit question when a filter is drafted', () => {
    expect(optionLabels(fields({ hero: buttonOn }).wrapper)).toEqual(['Kits prontos', 'Monte o seu', 'Acompanhar pedido'])
    expect(optionLabels(fields({ hero: { ...empty, cta: 'build' }, state: { sections: { kits: false, build: true, tracking: false }, about: true, footer: true }, fitQuestion: 'Qual a sua moto?' }).wrapper)).toEqual([
      'Monte o seu',
      'Sobre a loja',
      'Rodapé e contato',
      'Qual a sua moto?',
    ])
  })

  it.each([
    ['kits', 'Kits prontos', { sections: { kits: false, build: true, tracking: true } }],
    ['build', 'Monte o seu', { sections: { kits: true, build: false, tracking: true } }],
    ['about', 'Sobre a loja', {}],
    ['footer', 'Rodapé e contato', {}],
    ['fit', 'Qual a sua moto?', {}],
  ] as const)('keeps a saved %s button listed and selected after its destination went off, and says it is hidden', (cta, label, state) => {
    const { wrapper } = fields({ hero: { ...empty, cta }, state })

    expect(optionLabels(wrapper)).toContain(label)
    expect((wrapper.get('select').element as HTMLSelectElement).value).toBe(cta)
    expect(wrapper.text()).toContain('Destino oculto: este botão não aparece na loja.')
  })

  it('does not call a destination hidden while it leads somewhere', () => {
    expect(fields({ hero: buttonOn }).wrapper.text()).not.toContain('Destino oculto')
  })

  it('drafts what is typed and chosen, keeping the rest of the hero', async () => {
    const { wrapper, updates } = fields({ hero: { ...empty, title: 'a', cta: 'kits', focal: { x: 10, y: 20 } } })

    await wrapper.findAll('input')[0]?.setValue('Alta RPM Motos')
    await wrapper.findAll('input')[1]?.setValue('Texto')
    await wrapper.get('select').setValue('build')
    await wrapper.find('input[placeholder="Ver kits prontos"]').setValue('Ver tudo')

    expect(updates[0]).toEqual({ ...empty, title: 'Alta RPM Motos', cta: 'kits', focal: { x: 10, y: 20 } })
    expect(updates[1]?.text).toBe('Texto')
    expect(updates[2]?.cta).toBe('build')
    expect(updates[3]?.label).toBe('Ver tudo')
    expect(updates[3]?.focal).toEqual({ x: 10, y: 20 })
  })

  it('turns the button on with the first destination and off to no button', async () => {
    const { wrapper, updates } = fields({ state: { sections: { kits: false, build: true, tracking: true } } })

    await check(wrapper, 'Mostrar botão').setValue(true)
    expect(updates[0]?.cta).toBe('build')

    const on = fields({ hero: { ...buttonOn, label: 'Ver tudo' } })
    await check(on.wrapper, 'Mostrar botão').setValue(false)
    expect(on.updates[0]?.cta).toBe('')
  })

  it('disables the button switch with a visible reason while no destination is available', async () => {
    const { wrapper, updates } = fields({ state: { sections: { kits: false, build: false, tracking: false }, about: false, footer: false, fit: false } })
    const box = check(wrapper, 'Mostrar botão')
    const reason = 'Ligue Kits prontos, Monte o seu ou Acompanhar pedido para ter um destino.'

    expect((box.element as HTMLInputElement).disabled).toBe(true)
    expect(wrapper.text()).toContain(reason)
    expect(wrapper.get(`#${box.attributes('aria-describedby')}`).text()).toBe(reason)
    await box.setValue(true)
    expect(updates).toEqual([])
  })

  it('keeps the switch enabled and the reason away while a destination is available', () => {
    const { wrapper } = fields()

    expect((check(wrapper, 'Mostrar botão').element as HTMLInputElement).disabled).toBe(false)
    expect(wrapper.text()).not.toContain('para ter um destino')
  })

  it('sets the shade from the slider and goes back to the style\'s own', async () => {
    const { wrapper, updates } = fields()

    expect(wrapper.text()).toContain('Como no estilo')
    await wrapper.get('input[type=range]').setValue('50')
    expect(updates[0]?.shade).toBe(50)

    const set = fields({ hero: { ...empty, shade: 50 } })
    expect(set.wrapper.text()).toContain('50%')
    await set.wrapper.findAll('button').find((button) => button.text() === 'Voltar ao do estilo')?.trigger('click')
    expect(set.updates[0]?.shade).toBeNull()
  })

  it('sets the solid panel', async () => {
    const { wrapper, updates } = fields()

    await check(wrapper, 'Fundo sólido atrás do texto').setValue(true)

    expect(updates[0]?.panel).toBe(true)
  })

  it('suggests darkening only when the text sits on a photo and nothing is set', async () => {
    expect(fields().wrapper.text()).not.toContain('O texto fica sobre a foto.')
    expect(fields({ onPhoto: true, hero: { ...empty, panel: true } }).wrapper.text()).not.toContain('O texto fica sobre a foto.')

    const { wrapper, updates } = fields({ onPhoto: true })
    expect(wrapper.text()).toContain('O texto fica sobre a foto. Escurecer a foto ajuda a ler.')
    await wrapper.findAll('button').find((button) => button.text() === 'Escurecer 40%')?.trigger('click')
    expect(updates[0]?.shade).toBe(40)
  })

  it('shows the errors under their fields', () => {
    const { wrapper } = fields({
      hero: buttonOn,
      issues: {
        'hero.title': 'Use um título de até 60 caracteres.',
        'hero.text': 'Use um texto de até 160 caracteres.',
        'hero.cta': 'Escolha um destino da lista.',
        'hero.label': 'Use um texto de até 30 caracteres.',
      },
    })

    const text = wrapper.text()
    expect(text).toContain('Use um título de até 60 caracteres.')
    expect(text).toContain('Use um texto de até 160 caracteres.')
    expect(text).toContain('Escolha um destino da lista.')
    expect(text).toContain('Use um texto de até 30 caracteres.')
    expect(wrapper.findAll('[aria-invalid=true]')).toHaveLength(4)
  })
})
