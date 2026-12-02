import type { CatalogDisplay } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import { defaultCatalogDisplay, type SectionsDraft } from '../form'
import { motoField, motoWords, propOf } from '../testkit'
import CatalogTab from './CatalogTab.vue'

const sections: SectionsDraft = { kits: true, build: true, tracking: true, filterAttributeId: '' }

function catalog(display: CatalogDisplay = defaultCatalogDisplay) {
  const wrapper: ReturnType<typeof mount> = mount(CatalogTab, {
    props: {
      modelValue: sections,
      display,
      attributes: [motoField],
      words: motoWords,
      issues: {},
      busy: false,
      'onUpdate:modelValue': (value: SectionsDraft) => void wrapper.setProps({ modelValue: value }),
      'onUpdate:display': (value: CatalogDisplay) => void wrapper.setProps({ display: value }),
    },
  })
  return wrapper
}

const box = (wrapper: ReturnType<typeof catalog>, label: string) => {
  const found = wrapper.findAll('label').find((candidate) => candidate.text() === label)
  if (found === undefined) throw new Error(`no ${label}`)
  return found.get<HTMLInputElement>('input')
}

describe('CatalogTab', () => {
  it('keeps the sections and the filter, then the price display', () => {
    const wrapper = catalog()

    expect(wrapper.findAll('h2').map((heading) => heading.text())).toEqual(['Seções', 'Exibição de preços'])
    expect(wrapper.text()).toContain('O cliente escolhe peça por peça.')
    expect(wrapper.find('select').exists()).toBe(true)
  })

  it('offers the cash price as the priority and a switch for it, and drafts the change', async () => {
    const wrapper = catalog()

    expect(box(wrapper, 'Pagamento à vista / Pix').element.checked).toBe(true)
    await box(wrapper, 'Mostrar preço à vista / Pix').setValue(false)

    expect(propOf<CatalogDisplay>(wrapper, 'display')).toEqual({ ...defaultCatalogDisplay, showCash: false })
    expect(wrapper.text()).toContain('Preço na revisão do pedido')
  })

  it('shows the installment choices disabled, with the reason tied to each', () => {
    const wrapper = catalog()
    const reason = 'O Encomendo ainda não calcula parcelas. Estas opções passam a valer quando a loja tiver parcelamento configurado.'

    expect(wrapper.text()).toContain(reason)
    for (const label of ['Parcelamento no cartão', 'Mostrar parcelas', 'Mostrar total parcelado']) {
      const input = box(wrapper, label)
      expect(input.element.disabled).toBe(true)
      expect(wrapper.get(`#${input.attributes('aria-describedby')}`).text()).toBe(reason)
    }
    expect(box(wrapper, 'Mostrar preço à vista / Pix').element.disabled).toBe(false)
  })

  it('says products on request show Consultar produto whatever the settings', () => {
    expect(catalog().text()).toContain('Produtos com Preço sob consulta mostram Consultar produto, em qualquer configuração.')
  })

  it('still needs Kits prontos or Monte o seu', async () => {
    const wrapper = catalog()
    await box(wrapper, 'Kits prontos').setValue(false)

    expect(propOf<SectionsDraft>(wrapper, 'modelValue')).toMatchObject({ kits: false, build: true })
  })
})
