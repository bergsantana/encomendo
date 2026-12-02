import type { SectionState } from '@encomendo/storefront'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'

import type { HeaderDraft, Issues } from '../form'
import { propOf } from '../testkit'
import HeaderTab from './HeaderTab.vue'

const plain: HeaderDraft = { brand: 'logo_name', links: [], cart: '', cartLabel: '' }
const on: SectionState = { sections: { kits: true, build: true, tracking: true }, about: true, footer: true, fit: false }

// Focus tests need the form in the document.
enableAutoUnmount(afterEach)

function header(model: HeaderDraft = plain, options: { state?: SectionState; issues?: Issues } = {}) {
  const saved: unknown[] = []
  const wrapper: ReturnType<typeof mount> = mount(HeaderTab, {
    attachTo: document.body,
    props: {
      modelValue: model,
      state: options.state ?? on,
      issues: options.issues ?? {},
      busy: false,
      'onUpdate:modelValue': (value: HeaderDraft) => void wrapper.setProps({ modelValue: value }),
      onSave: () => saved.push(true),
    },
  })
  return { wrapper, saved }
}

type Wrapper = ReturnType<typeof header>['wrapper']
const draft = (wrapper: Wrapper) => propOf<HeaderDraft>(wrapper, 'modelValue')
const radio = (wrapper: Wrapper, label: string) => {
  const found = wrapper.findAll('label').find((candidate) => candidate.text() === label)
  if (found === undefined) throw new Error(`no ${label}`)
  return found.get('input')
}
const button = (wrapper: Wrapper, name: string) => {
  const found = wrapper.findAll('button').find((candidate) => candidate.attributes('aria-label') === name || candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}

describe('HeaderTab', () => {
  it('offers what the header shows of the store, with today\'s choice on', () => {
    const { wrapper } = header()

    expect(wrapper.findAll('legend').map((legend) => legend.text())).toEqual(['Mostrar', 'Links do cabeçalho', 'Carrinho no cabeçalho'])
    expect((radio(wrapper, 'Logo e nome').element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.findAll('input[type=radio]').map((input) => input.element.closest('label')?.textContent?.trim())).toEqual([
      'Logo e nome',
      'Só o logo',
      'Só o nome',
      'Não mostrar no cabeçalho',
      'Só ícone',
      'Ícone e texto',
      'Só texto',
    ])
  })

  it('changes the brand and the cart, and asks for the cart\'s words only with a cart', async () => {
    const { wrapper } = header()
    expect(wrapper.text()).not.toContain('Texto do carrinho')

    await radio(wrapper, 'Só o logo').setValue(true)
    await radio(wrapper, 'Ícone e texto').setValue(true)

    expect(draft(wrapper)).toMatchObject({ brand: 'logo', cart: 'icon_text' })
    const words = wrapper.get<HTMLInputElement>('input[placeholder="Carrinho"]')
    expect(wrapper.text()).toContain('Texto do carrinho')
    await words.setValue('Sacola')
    expect(draft(wrapper).cartLabel).toBe('Sacola')
  })

  it('adds a link up to three, then says why it cannot add another', async () => {
    const { wrapper } = header()

    for (let count = 0; count < 3; count++) await button(wrapper, 'Adicionar link').trigger('click')

    expect(draft(wrapper).links).toHaveLength(3)
    expect(wrapper.findAll('fieldset.link legend').map((legend) => legend.text())).toEqual(['Link 1', 'Link 2', 'Link 3'])
    expect((button(wrapper, 'Adicionar link').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.text()).toContain('Use até 3 links.')
  })

  it('edits the words and the destination of a link, from the page\'s sections only', async () => {
    const { wrapper } = header({ ...plain, links: [{ label: 'Kits', target: 'kits' }] })

    expect(wrapper.findAll('select option').map((option) => option.text())).toEqual(['Kits prontos', 'Monte o seu', 'Acompanhar pedido', 'Sobre a loja', 'Rodapé e contato'])
    await wrapper.get('fieldset.link input').setValue('Nossos kits')
    await wrapper.get('select').setValue('about')

    expect(draft(wrapper).links).toEqual([{ label: 'Nossos kits', target: 'about' }])
  })

  it('moves a link up and down, removes it, and names each button by its link', async () => {
    const { wrapper } = header({
      ...plain,
      links: [
        { label: 'A', target: 'kits' },
        { label: 'B', target: 'build' },
      ],
    })

    expect((button(wrapper, 'Subir link 1').element as HTMLButtonElement).disabled).toBe(true)
    expect((button(wrapper, 'Descer link 2').element as HTMLButtonElement).disabled).toBe(true)
    await button(wrapper, 'Descer link 1').trigger('click')
    expect(draft(wrapper).links.map((link) => link.label)).toEqual(['B', 'A'])
    await button(wrapper, 'Subir link 2').trigger('click')
    expect(draft(wrapper).links.map((link) => link.label)).toEqual(['A', 'B'])
    await button(wrapper, 'Remover link 1').trigger('click')
    expect(draft(wrapper).links).toEqual([{ label: 'B', target: 'build' }])
  })

  it('keeps the focus on the moved link\'s own button, or the other one when it is now disabled', async () => {
    const { wrapper } = header({ ...plain, links: [{ label: 'A', target: 'kits' }, { label: 'B', target: 'build' }, { label: 'C', target: 'about' }] })

    const down = button(wrapper, 'Descer link 1').element as HTMLButtonElement
    down.focus()
    await button(wrapper, 'Descer link 1').trigger('click')
    await flushPromises()
    expect(draft(wrapper).links.map((link) => link.label)).toEqual(['B', 'A', 'C'])
    expect(document.activeElement).toBe(button(wrapper, 'Descer link 2').element)

    await button(wrapper, 'Descer link 2').trigger('click')
    await flushPromises()
    expect(draft(wrapper).links.map((link) => link.label)).toEqual(['B', 'C', 'A'])
    expect(document.activeElement).toBe(button(wrapper, 'Subir link 3').element)
  })

  it('moves the focus to the next link\'s first field after removing, then to the add button', async () => {
    const { wrapper } = header({ ...plain, links: [{ label: 'A', target: 'kits' }, { label: 'B', target: 'build' }] })

    await button(wrapper, 'Remover link 1').trigger('click')
    await flushPromises()
    expect(draft(wrapper).links.map((link) => link.label)).toEqual(['B'])
    expect(document.activeElement).toBe(wrapper.get('fieldset.link input').element)

    await button(wrapper, 'Remover link 1').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(button(wrapper, 'Adicionar link').element)
  })

  it('moves the focus to the new link\'s first field after adding', async () => {
    const { wrapper } = header({ ...plain, links: [{ label: 'A', target: 'kits' }] })

    await button(wrapper, 'Adicionar link').trigger('click')
    await flushPromises()

    expect(document.activeElement).toBe(wrapper.findAll('fieldset.link')[1]?.get('input').element)
  })

  it('marks a link whose section is off, with words, and keeps it', () => {
    const { wrapper } = header({ ...plain, links: [{ label: 'Acompanhe', target: 'tracking' }, { label: 'Kits', target: 'kits' }] }, {
      state: { ...on, sections: { kits: true, build: true, tracking: false } },
    })

    expect(wrapper.findAll('fieldset.link').map((link) => link.text().includes('Destino oculto: este link não aparece na loja.'))).toEqual([true, false])
  })

  it('shows the errors next to their fields and saves with the one button', async () => {
    const { wrapper, saved } = header({ ...plain, links: [{ label: '', target: 'kits' }], cart: 'icon' }, {
      issues: { 'header.links[0].label': 'Informe o texto.', 'header.cartLabel': 'Use um texto de até 20 caracteres.' },
    })

    expect(wrapper.text()).toContain('Informe o texto.')
    expect(wrapper.text()).toContain('Use um texto de até 20 caracteres.')
    expect(wrapper.findAll('[aria-invalid=true]')).toHaveLength(2)
    await wrapper.get('form').trigger('submit')
    expect(saved).toEqual([true])
    expect(wrapper.findAll('button').filter((candidate) => candidate.text() === 'Salvar')).toHaveLength(1)
  })
})
