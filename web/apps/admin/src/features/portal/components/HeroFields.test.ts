import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import type { HeroDraft, Issues } from '../form'
import HeroFields from './HeroFields.vue'

const empty: HeroDraft = { title: '', text: '', cta: '', focal: null }

function fields(props: { hero?: HeroDraft; kits?: boolean; build?: boolean; fitQuestion?: string | null; issues?: Issues } = {}) {
  const updates: HeroDraft[] = []
  const wrapper = mount(HeroFields, {
    props: {
      hero: props.hero ?? empty,
      issues: props.issues ?? {},
      kits: props.kits ?? true,
      build: props.build ?? true,
      fitQuestion: props.fitQuestion ?? null,
      fitFallback: 'Qual a sua moto?',
      storeName: 'Alta RPM',
      description: 'Peças para a sua moto',
      'onUpdate:hero': (hero: HeroDraft) => updates.push(hero),
    },
    slots: { default: '<p class="slotted">Enquadramento</p>' },
  })
  return { wrapper, updates }
}

const optionLabels = (wrapper: ReturnType<typeof fields>['wrapper']) => wrapper.findAll('option').map((option) => option.text())

describe('HeroFields', () => {
  it('is the Capa section with its three fields, hints and the store\'s own words as placeholders', () => {
    const { wrapper } = fields()

    expect(wrapper.get('h2').text()).toBe('Capa')
    expect(wrapper.find('input[placeholder="Alta RPM"]').exists()).toBe(true)
    expect(wrapper.find('input[placeholder="Peças para a sua moto"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Até 60 caracteres. Vazio: o nome da loja.')
    expect(wrapper.text()).toContain('Até 160 caracteres. Vazio: a descrição da loja.')
    expect(wrapper.findAll('label').map((label) => label.text())).toEqual(['Título da capa', 'Texto da capa', 'Botão da capa'])
    expect(wrapper.find('.slotted').exists()).toBe(true)
  })

  it('offers the buttons of the sections that are on, and the fit question when a filter is drafted', () => {
    expect(optionLabels(fields().wrapper)).toEqual(['Sem botão', 'Ver kits prontos', 'Monte o seu'])
    expect(optionLabels(fields({ kits: false, build: true, fitQuestion: 'Qual a sua moto?' }).wrapper)).toEqual(['Sem botão', 'Monte o seu', 'Qual a sua moto?'])
    expect(optionLabels(fields({ kits: true, build: false }).wrapper)).toEqual(['Sem botão', 'Ver kits prontos'])
  })

  it.each([
    ['kits', 'Ver kits prontos', { kits: false }],
    ['build', 'Monte o seu', { build: false }],
    ['fit', 'Qual a sua moto?', {}],
  ] as const)('keeps a saved %s button listed and selected after its target went off', (cta, label, off) => {
    const { wrapper } = fields({ hero: { ...empty, cta }, ...off })

    expect(optionLabels(wrapper)).toContain(label)
    expect((wrapper.get('select').element as HTMLSelectElement).value).toBe(cta)
  })

  it('drafts what is typed and chosen, keeping the rest of the hero', async () => {
    const { wrapper, updates } = fields({ hero: { title: 'a', text: '', cta: '', focal: { x: 10, y: 20 } } })

    await wrapper.findAll('input')[0]?.setValue('Alta RPM Motos')
    await wrapper.findAll('input')[1]?.setValue('Texto')
    await wrapper.get('select').setValue('build')
    await wrapper.get('select').setValue('')

    expect(updates[0]).toEqual({ title: 'Alta RPM Motos', text: '', cta: '', focal: { x: 10, y: 20 } })
    expect(updates[1]).toEqual({ title: 'a', text: 'Texto', cta: '', focal: { x: 10, y: 20 } })
    expect(updates[2]?.cta).toBe('build')
    expect(updates[3]?.cta).toBe('')
  })

  it('shows the errors under their fields', () => {
    const { wrapper } = fields({
      issues: { 'hero.title': 'Use um título de até 60 caracteres.', 'hero.text': 'Use um texto de até 160 caracteres.', 'hero.cta': 'Escolha um destino da lista.' },
    })

    const text = wrapper.text()
    expect(text).toContain('Use um título de até 60 caracteres.')
    expect(text).toContain('Use um texto de até 160 caracteres.')
    expect(text).toContain('Escolha um destino da lista.')
    expect(wrapper.findAll('[aria-invalid=true]')).toHaveLength(3)
  })
})
