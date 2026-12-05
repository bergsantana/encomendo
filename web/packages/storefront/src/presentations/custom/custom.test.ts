import type { StoreCatalog, StoreItem, StorePage } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { StoreHomeProps } from '../homeContract'
import { presentationFor } from '../registry'
import StoreHome from '../StoreHome.vue'
import Home from './Home.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const filter = { attributeId: 'at-1', name: 'Moto', question: 'Qual a sua moto?', values: [{ id: 'v-1', label: 'CG 160' }] }
const exhaust: StoreItem = { id: 'it-1', name: 'Escapamento', categoryId: 'cat-1', price: brl(149000), priceOnRequest: false, readyDays: 12, fitsValueIds: [], options: [], photos: [{ url: '/api/v1/store/photos/ex' }] }
const seat: StoreItem = { id: 'it-2', name: 'Banco', categoryId: 'cat-2', price: brl(89000), priceOnRequest: false, readyDays: 12, fitsValueIds: [], options: [], photos: [] }
const catalog: StoreCatalog = {
  categories: [
    { id: 'cat-1', name: 'Escapamentos' },
    { id: 'cat-2', name: 'Bancos' },
  ],
  items: [exhaust, seat],
  kits: [
    {
      id: 'kit-1',
      name: 'Kit Touring',
      description: '',
      price: brl(90000),
      priceOnRequest: false,
      singleItemsTotal: brl(90000),
      discount: brl(0),
      swapDiscount: 'keep',
      totalDays: 10,
      fitsValueIds: [],
      photos: [],
      items: [{ itemId: 'it-2', name: 'Banco', quantity: 1, unitPrice: brl(90000), readyDays: 8, swappable: false, alternatives: [], options: [] }],
    },
  ],
}

function storePage(overrides: Partial<StorePage> = {}): StorePage {
  return {
    published: true,
    takesOrders: true,
    name: 'Alta RPM',
    words,
    colour: 'laranja',
    sections: { kits: true, build: true, tracking: true },
    info: { description: 'Peças e kits para a sua moto.', hours: 'Seg a sex, 9h às 18h', extra: [] },
    presentationKey: 'motos_cruiser_1',
    hero: { title: 'Sua moto do seu jeito', cta: 'fit' },
    cover: { url: '/api/v1/store/photos/cover' },
    filter,
    ...overrides,
  }
}

function props(overrides: Partial<StoreHomeProps> = {}): StoreHomeProps {
  return {
    page: storePage(),
    catalog,
    catalogState: { loading: false, error: null },
    fits: { selected: 'v-1', answered: true, nothingForSelected: false },
    view: 'home',
    cart: { quantities: { 'it-2': 1 }, readyNow: {}, quote: null, quoting: false, count: 1 },
    links: { kits: '/?secao=kits', build: '/monte', order: '/pedido' },
    trackingHost: 'altarpm.encomendo.com.br',
    ...overrides,
  }
}

const button = (wrapper: ReturnType<typeof mount>, name: string) => wrapper.findAll('button').find((found) => found.text() === name)
const scrolled = vi.fn()

beforeEach(() => {
  // jsdom has no layout, so no scrolling: record the call instead.
  Element.prototype.scrollIntoView = scrolled
})

afterEach(() => {
  scrolled.mockClear()
  document.body.innerHTML = ''
})

describe('the Custom style', () => {
  it('is the registry entry for motos_cruiser_1, with a graphite header and its own home', () => {
    const entry = presentationFor('motos_cruiser_1')

    expect(entry?.key).toBe('motos_cruiser_1')
    expect(entry?.header).toBe('graphite')
    expect(entry?.home).toBe(Home)
  })

  it('is what StoreHome draws for its key', () => {
    const home = mount(StoreHome, { props: props() })

    expect(home.findComponent(Home).exists()).toBe(true)
  })
})

describe('CustomHome', () => {
  it('shows the hero, the fit bar, both paths, the tiles, the item tiles, the order column, tracking and Sobre a loja', () => {
    const home = mount(Home, { props: props() })
    const headings = home.findAll('h2').map((heading) => heading.text())

    expect(headings).toEqual(['Sua moto do seu jeito', 'Monte o seu', 'Seu pedido', 'Acompanhar pedido', 'Sobre a loja'])
    expect(home.get('section[aria-label="Moto"]').text()).toContain('Moto: CG 160')
    expect(home.findAll('a').map((link) => link.text())).toEqual(expect.arrayContaining(['Kits prontos', 'Monte o seu']))
    expect(button(home, 'Escapamentos')?.find('img').attributes('src')).toBe('/api/v1/store/photos/ex')
    expect(button(home, 'Bancos')?.find('img').exists()).toBe(false)
    expect(home.findAll('article.item-card--tile')).toHaveLength(2)
    expect(home.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
    expect(home.text()).toContain('Seg a sex, 9h às 18h')
  })

  it('asks "Serve em" first and shows nothing to buy until the client answers', () => {
    const home = mount(Home, { props: props({ fits: { selected: null, answered: false, nothingForSelected: false } }) })

    expect(home.findAll('h2').map((heading) => heading.text())).toContain('Qual a sua moto?')
    expect(home.find('article').exists()).toBe(false)
    expect(home.find('aside').exists()).toBe(false)
    expect(home.findAll('a').map((link) => link.text())).not.toContain('Kits prontos')
  })

  it('moves focus to the fit control from the hero button', async () => {
    const home = mount(Home, { props: props(), attachTo: document.body })

    await button(home, 'Qual a sua moto?')?.trigger('click')
    expect(document.activeElement?.textContent?.trim()).toBe('Alterar')
  })

  it('draws no hero without one, and the kits on the kits view', () => {
    const home = mount(Home, { props: props({ page: storePage({ hero: undefined }), view: 'kits' }) })

    expect(home.findAll('h2').map((heading) => heading.text())).toEqual(['Kits prontos', 'Seu pedido', 'Acompanhar pedido', 'Sobre a loja'])
    expect(home.get('a[aria-current="page"]').text()).toBe('Kits prontos')
  })

  it('narrows the grid to a tile\'s category and scrolls to it', async () => {
    const home = mount(Home, { props: props() })

    await button(home, 'Bancos')?.trigger('click')
    await home.vm.$nextTick()
    expect(home.findAll('article h3').map((name) => name.text())).toEqual(['Banco'])
    expect(button(home, 'Bancos')?.attributes('aria-pressed')).toBe('true')
    expect(scrolled).toHaveBeenCalledTimes(1)
  })

  it('passes up the item whose name is chosen, to open its detail', async () => {
    const home = mount(Home, { props: props({ page: storePage({ hero: { cta: 'build' } }) }) })

    await home.findAll('h3 button').find((trigger) => trigger.text() === 'Escapamento')?.trigger('click')

    expect(home.emitted('openItem')).toEqual([[exhaust]])
    expect(home.emitted('add')).toBeUndefined()
  })

  it('reports what the client does', async () => {
    const home = mount(Home, { props: props({ page: storePage({ hero: { cta: 'build' } }) }) })

    await home.get('button[aria-label="Adicionar Escapamento"]').trigger('click')
    await home.get('button[aria-label="Aumentar Banco"]').trigger('click')
    await home.findAll('a').find((link) => link.text() === 'Kits prontos')?.trigger('click', { button: 0 })
    await home.get('.hero a').trigger('click', { button: 0 })
    await button(home, 'Ver tudo')?.trigger('click')
    await home.get('#acompanhar input').setValue('https://altarpm.encomendo.com.br/p/tok_1')
    await home.get('#acompanhar form').trigger('submit')

    expect(home.emitted('add')).toEqual([[exhaust]])
    expect(home.emitted('change')).toEqual([[seat, 2]])
    expect(home.emitted('navigate')).toEqual([['kits'], ['build']])
    expect(home.emitted('selectFits')).toEqual([[null]])
    expect(home.emitted('track')).toEqual([['tok_1']])
  })

  it('opens a kit, links the order and tries the catalog again', async () => {
    const kits = mount(Home, { props: props({ view: 'kits' }) })
    await kits.get('button[aria-label="Ver kit Kit Touring"]').trigger('click')
    expect(kits.emitted('openKit')).toEqual([['kit-1']])

    const failed = mount(Home, { props: props({ catalog: null, catalogState: { loading: false, error: 'O servidor não respondeu.' } }) })
    expect(failed.get('[role="alert"]').text()).toContain('O servidor não respondeu.')
    await button(failed, 'Tentar de novo')?.trigger('click')
    expect(failed.emitted('retryCatalog')).toHaveLength(1)

    const loading = mount(Home, { props: props({ catalog: null, catalogState: { loading: true, error: null } }) })
    expect(loading.get('[role="status"]').text()).toBe('Carregando a loja…')
    // The order column does not wait for the catalog: the cart is already the client's.
    expect(failed.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
    expect(loading.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
  })

  it('marks the current path with aria-current', () => {
    const home = mount(Home, { props: props() })
    const paths = home.findAll('ul.custom__paths a')

    expect(paths.map((link) => link.attributes('aria-current'))).toEqual([undefined, 'page'])
    expect(mount(Home, { props: props({ view: 'kits' }) }).findAll('ul.custom__paths a').map((link) => link.attributes('aria-current'))).toEqual(['page', undefined])
  })

  it('opens the only section directly, with no paths', () => {
    const kitsOnly = mount(Home, { props: props({ page: storePage({ sections: { kits: true, build: false, tracking: false }, filter: undefined, hero: {} }) }) })

    expect(kitsOnly.findAll('h2').map((heading) => heading.text())).toEqual(['Alta RPM', 'Kits prontos', 'Seu pedido', 'Sobre a loja'])
    expect(kitsOnly.findAll('a').map((link) => link.text())).not.toContain('Monte o seu')
  })
})
