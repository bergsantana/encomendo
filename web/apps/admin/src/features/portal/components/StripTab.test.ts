import type { SectionState } from '@encomendo/storefront'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'

import type { Issues, StripDraft, StripItemDraft } from '../form'
import { propOf } from '../testkit'
import StripTab from './StripTab.vue'

const item = (patch: Partial<StripItemDraft> = {}): StripItemDraft => ({ text: 'Frete', icon: '', kind: 'info', target: '', url: '', ...patch })
const on: SectionState = { sections: { kits: true, build: true, tracking: true }, about: true, footer: true, fit: false }

// Focus tests need the form in the document.
enableAutoUnmount(afterEach)

function strip(model: StripDraft = { visible: true, items: [] }, options: { state?: SectionState; issues?: Issues } = {}) {
  const saved: unknown[] = []
  const wrapper: ReturnType<typeof mount> = mount(StripTab, {
    attachTo: document.body,
    props: {
      modelValue: model,
      state: options.state ?? on,
      issues: options.issues ?? {},
      busy: false,
      'onUpdate:modelValue': (value: StripDraft) => void wrapper.setProps({ modelValue: value }),
      onSave: () => saved.push(true),
    },
  })
  return { wrapper, saved }
}

type Wrapper = ReturnType<typeof strip>['wrapper']
const draft = (wrapper: Wrapper) => propOf<StripDraft>(wrapper, 'modelValue')
const button = (wrapper: Wrapper, name: string) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.attributes('aria-label') === name || candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}
/** select finds one select of an item by its label. */
const select = (wrapper: Wrapper, index: number, label: string) => {
  const found = wrapper.findAll('fieldset.item')[index]?.findAll('label').find((candidate) => candidate.text() === label)
  const id = found?.attributes('for')
  if (id === undefined) throw new Error(`no ${label} in item ${index + 1}`)
  return wrapper.get<HTMLSelectElement>(`#${id}`)
}

describe('StripTab', () => {
  it('starts with the switch on and no items, and adds up to four, saying why it stops', async () => {
    const { wrapper } = strip()

    expect((wrapper.get('input[type=checkbox]').element as HTMLInputElement).checked).toBe(true)
    for (let count = 0; count < 4; count++) await button(wrapper, 'Adicionar item').trigger('click')

    expect(draft(wrapper).items).toHaveLength(4)
    expect((button(wrapper, 'Adicionar item').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).toContain('Use até 4 itens.')
  })

  it('hides the strip without losing its items', async () => {
    const { wrapper } = strip({ visible: true, items: [item()] })

    await wrapper.get('input[type=checkbox]').setValue(false)

    expect(draft(wrapper)).toEqual({ visible: false, items: [item()] })
  })

  it('lists the twelve icons and the three types by name, and draws the icon chosen next to its select', async () => {
    const { wrapper } = strip({ visible: true, items: [item()] })

    expect(select(wrapper, 0, 'Ícone').findAll('option').map((option) => option.text())).toEqual([
      'Sem ícone', 'Vídeo', 'Atendimento', 'Comunidade', 'Calendário', 'Entrega', 'Garantia', 'Ferramenta', 'Prazo', 'Estrela', 'WhatsApp', 'Pacote', 'Coração',
    ])
    expect(select(wrapper, 0, 'Tipo').findAll('option').map((option) => option.text())).toEqual(['Só texto', 'Link', 'Botão'])
    expect(wrapper.find('.icon__preview').exists()).toBe(false)

    await select(wrapper, 0, 'Ícone').setValue('truck')

    expect(draft(wrapper).items[0]?.icon).toBe('truck')
    expect(wrapper.get('.icon__preview').attributes('aria-hidden')).toBe('true')
  })

  it('asks for a destination only for a link or a button, and for an address only when it is external', async () => {
    const { wrapper } = strip({ visible: true, items: [item()] })
    expect(wrapper.text()).not.toContain('Leva para')

    await select(wrapper, 0, 'Tipo').setValue('link')
    expect(select(wrapper, 0, 'Leva para').findAll('option').map((option) => option.text())).toEqual([
      'Escolha um destino', 'Kits prontos', 'Monte o seu', 'Acompanhar pedido', 'Sobre a loja', 'Rodapé e contato', 'Endereço externo',
    ])
    expect(wrapper.find('input[inputmode=url]').exists()).toBe(false)

    await select(wrapper, 0, 'Leva para').setValue('external')
    await wrapper.get('input[inputmode=url]').setValue('https://loja.com.br')

    expect(draft(wrapper).items[0]).toMatchObject({ kind: 'link', target: 'external', url: 'https://loja.com.br' })
    expect(wrapper.text()).toContain('Comece com https://. Abre em outra aba.')
  })

  it('marks a link whose section is off, and never for plain text', () => {
    const state = { ...on, sections: { kits: true, build: true, tracking: false } }
    const { wrapper } = strip({ visible: true, items: [item({ kind: 'button', target: 'tracking' }), item({ kind: 'info', target: 'tracking' }), item({ kind: 'link', target: 'kits' })] }, { state })

    expect(wrapper.findAll('fieldset.item').map((entry) => entry.text().includes('Destino oculto'))).toEqual([true, false, false])
  })

  it('reorders and removes items, naming each button by its item', async () => {
    const { wrapper } = strip({ visible: true, items: [item({ text: 'A' }), item({ text: 'B' }), item({ text: 'C' })] })

    await button(wrapper, 'Descer item 1').trigger('click')
    expect(draft(wrapper).items.map((entry) => entry.text)).toEqual(['B', 'A', 'C'])
    await button(wrapper, 'Subir item 3').trigger('click')
    expect(draft(wrapper).items.map((entry) => entry.text)).toEqual(['B', 'C', 'A'])
    await button(wrapper, 'Remover item 2').trigger('click')
    expect(draft(wrapper).items.map((entry) => entry.text)).toEqual(['B', 'A'])
  })

  it('keeps the focus on the moved item\'s own button, or the other one when it is now disabled', async () => {
    const { wrapper } = strip({ visible: true, items: [item({ text: 'A' }), item({ text: 'B' }), item({ text: 'C' })] })

    await button(wrapper, 'Subir item 3').trigger('click')
    await flushPromises()
    expect(draft(wrapper).items.map((entry) => entry.text)).toEqual(['A', 'C', 'B'])
    expect(document.activeElement).toBe(button(wrapper, 'Subir item 2').element)

    await button(wrapper, 'Subir item 2').trigger('click')
    await flushPromises()
    expect(draft(wrapper).items.map((entry) => entry.text)).toEqual(['C', 'A', 'B'])
    expect(document.activeElement).toBe(button(wrapper, 'Descer item 1').element)
  })

  it('moves the focus after removing and after adding an item', async () => {
    const { wrapper } = strip({ visible: true, items: [item({ text: 'A' }), item({ text: 'B' })] })

    await button(wrapper, 'Remover item 1').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('fieldset.item input').element)

    await button(wrapper, 'Remover item 1').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(button(wrapper, 'Adicionar item').element)

    await button(wrapper, 'Adicionar item').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.get('fieldset.item input').element)
  })

  it('shows the errors next to the fields and saves with the one button', async () => {
    const { wrapper, saved } = strip(
      { visible: true, items: [item({ text: '', kind: 'link', target: 'external', url: 'http://x' })] },
      { issues: { 'strip.items[0].text': 'Informe o texto.', 'strip.items[0].url': 'Use um endereço que comece com https://.', 'strip.items': 'Use até 4 itens.' } },
    )

    expect(wrapper.text()).toContain('Informe o texto.')
    expect(wrapper.text()).toContain('Use um endereço que comece com https://.')
    expect(wrapper.get('[role=alert]').text()).toBe('Use até 4 itens.')
    await wrapper.get('form').trigger('submit')
    expect(saved).toEqual([true])
  })
})
