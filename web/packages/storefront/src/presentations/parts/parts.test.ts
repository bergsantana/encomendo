import type { StoreCategory, StoreItem, StoreKit, StoreWords } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import CatalogBrowser from './CatalogBrowser.vue'
import KitsSection from './KitsSection.vue'
import TrackingBox from './TrackingBox.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words: StoreWords = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }

function item(overrides: Partial<StoreItem> = {}): StoreItem {
  return { id: 'it-1', name: 'Espelho retrovisor', categoryId: 'cat-1', price: brl(8000), priceOnRequest: false, readyDays: 4, fitsValueIds: [], options: [], photos: [], ...overrides }
}

const items = [item(), item({ id: 'it-2', name: 'Capa de banco', categoryId: 'cat-2' })]
const categories: StoreCategory[] = [{ id: 'cat-1', name: 'Retrovisores' }, { id: 'cat-2', name: 'Capas' }]

function kit(overrides: Partial<StoreKit> = {}): StoreKit {
  return {
    id: 'kit-1',
    name: 'Kit Touring',
    description: 'Banco e manopla.',
    price: brl(90000),
    priceOnRequest: false,
    singleItemsTotal: brl(100000),
    discount: brl(10000),
    swapDiscount: 'keep',
    totalDays: 10,
    fitsValueIds: [],
    photos: [],
    items: [{ itemId: 'it-1', name: 'Banco', quantity: 1, unitPrice: brl(90000), readyDays: 8, swappable: false, alternatives: [], options: [] }],
    ...overrides,
  }
}

function browser(props: Partial<InstanceType<typeof CatalogBrowser>['$props']> = {}) {
  return mount(CatalogBrowser, { props: { items, categories, words, quantities: { 'it-2': 2 }, readyNow: { 'it-2': true }, ...props } })
}

const chip = (wrapper: ReturnType<typeof browser>, name: string) => wrapper.findAll('button').find((button) => button.text() === name)

describe('KitsSection', () => {
  it('lists one card per kit and passes "Ver kit" up', async () => {
    const wrapper = mount(KitsSection, { props: { kits: [kit(), kit({ id: 'kit-2', name: 'Kit Manopla' })], words } })

    expect(wrapper.get('h2').text()).toBe('Kits prontos')
    expect(wrapper.findAll('li')).toHaveLength(2)
    await wrapper.get('button[aria-label="Ver kit Kit Manopla"]').trigger('click')
    expect(wrapper.emitted('open')).toEqual([['kit-2']])
  })

  it('says there is no kit, for the chosen value when the page is filtered', () => {
    expect(mount(KitsSection, { props: { kits: [], words } }).text()).toContain('Nenhum kit no momento.')
    expect(mount(KitsSection, { props: { kits: [], words, fitsLabel: 'CG 160' } }).text()).toContain('Nenhum kit para CG 160.')
  })
})

describe('CatalogBrowser', () => {
  it('shows the items with the cart quantities and "Pronta entrega", and passes add and change up', async () => {
    const wrapper = browser()

    expect(wrapper.get('h2').text()).toBe('Monte o seu')
    expect(wrapper.text()).toContain('Buscar peça')
    expect(wrapper.text()).toContain('Pronta entrega')
    await wrapper.get('button[aria-label="Adicionar Espelho retrovisor"]').trigger('click')
    await wrapper.get('button[aria-label="Aumentar Capa de banco"]').trigger('click')

    expect(wrapper.emitted('add')).toEqual([[items[0]]])
    expect(wrapper.emitted('change')).toEqual([[items[1], 3]])
  })

  it('passes up the item whose name is chosen, to open its detail', async () => {
    const wrapper = browser()

    await wrapper.get('h3 button').trigger('click')

    expect(wrapper.emitted('open')).toEqual([[items[0]]])
    expect(wrapper.emitted('add')).toBeUndefined()
  })

  it('narrows by chip and by search, accents and case aside, and says when nothing is found', async () => {
    const wrapper = browser()

    await chip(wrapper, 'Capas')?.trigger('click')
    expect(wrapper.text()).not.toContain('Espelho retrovisor')
    expect(wrapper.emitted('update:category')).toEqual([['cat-2']])

    await chip(wrapper, 'Todas')?.trigger('click')
    await wrapper.get('input').setValue('ESPELHO')
    expect(wrapper.text()).toContain('Espelho retrovisor')
    expect(wrapper.text()).not.toContain('Capa de banco')

    await wrapper.get('input').setValue('xyz')
    expect(wrapper.text()).toContain('Nada encontrado.')
  })

  it('takes the category from its model, so tiles or a rail can choose it', async () => {
    const wrapper = browser({ category: 'cat-1' })

    expect(wrapper.text()).toContain('Espelho retrovisor')
    expect(wrapper.text()).not.toContain('Capa de banco')
    expect(chip(wrapper, 'Retrovisores')?.attributes('aria-pressed')).toBe('true')

    await wrapper.setProps({ category: null })
    expect(wrapper.text()).toContain('Capa de banco')
  })

  it('says "Nada disponível no momento." for an empty catalog, and "Nada encontrado." for an empty filtered one', () => {
    expect(browser({ items: [], categories: [] }).text()).toContain('Nada disponível no momento.')
    const filtered = browser({ items: [], categories: [], filtered: true })
    expect(filtered.text()).toContain('Nada encontrado.')
    expect(filtered.find('[aria-label="Categorias"]').exists()).toBe(false)
  })
})

describe('TrackingBox', () => {
  it('passes up the token of a link of its own host', async () => {
    const wrapper = mount(TrackingBox, { props: { host: 'altarpm.encomendo.com.br' } })

    expect(wrapper.get('section').attributes('id')).toBe('acompanhar')
    await wrapper.get('input').setValue('https://altarpm.encomendo.com.br/p/tok_abc123')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('open')).toEqual([['tok_abc123']])
    expect(wrapper.text()).not.toContain('Não achamos este pedido.')
  })

  it('keeps a link of another host in the box and says it found nothing', async () => {
    const wrapper = mount(TrackingBox, { props: { host: 'altarpm.encomendo.com.br' } })

    await wrapper.get('input').setValue('https://outra.encomendo.com.br/p/tok_abc123')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('open')).toBeUndefined()
    expect(wrapper.text()).toContain('Não achamos este pedido. Confira o link que a loja enviou.')
  })
})
