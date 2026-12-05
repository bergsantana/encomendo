import type { StoreCatalog, StoreItem, StorePage } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { roleVariables } from '../roles'
import type { StoreHomeProps } from '../homeContract'
import { presentationFor } from '../registry'
import StoreHome from '../StoreHome.vue'
import Home from './Home.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const filter = { attributeId: 'at-1', name: 'Moto', question: 'Qual a sua moto?', values: [{ id: 'v-1', label: 'CG 160' }] }
const exhaust: StoreItem = { id: 'it-1', name: 'Escapamento', categoryId: 'cat-1', price: brl(149000), priceOnRequest: false, readyDays: 12, fitsValueIds: [], options: [], photos: [] }
const seat: StoreItem = { id: 'it-2', name: 'Banco', categoryId: 'cat-2', price: brl(89000), priceOnRequest: false, readyDays: 12, fitsValueIds: [], options: [], photos: [] }
const catalog: StoreCatalog = {
  categories: [
    { id: 'cat-1', name: 'Escapamentos' },
    { id: 'cat-2', name: 'Bancos' },
    { id: 'cat-3', name: 'Alforjes' },
  ],
  items: [exhaust, seat],
  kits: [],
}

function storePage(overrides: Partial<StorePage> = {}): StorePage {
  return {
    published: true,
    takesOrders: true,
    name: 'Alta RPM',
    words,
    colour: 'vinho',
    sections: { kits: true, build: true, tracking: true },
    info: { description: 'Peças e kits para a sua moto.', hours: 'Seg a sex, 9h às 18h', extra: [] },
    presentationKey: 'motos_cruiser_2',
    hero: { title: 'Estrada, estilo e personalização', cta: 'build' },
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
    cart: { quantities: {}, readyNow: {}, quote: null, quoting: false, count: 0 },
    links: { kits: '/?secao=kits', build: '/monte', order: '/pedido' },
    trackingHost: 'altarpm.encomendo.com.br',
    ...overrides,
  }
}

/** mountHome mounts the home; it is async so the tests read the same after any awaited event. */
async function mountHome(overrides: Partial<StoreHomeProps> = {}) {
  const home = mount(Home, { props: props(overrides) })
  await home.vm.$nextTick()
  return home
}

const button = (wrapper: ReturnType<typeof mount>, name: string) => wrapper.findAll('button').find((found) => found.text() === name)
const scrolled = vi.fn()

beforeEach(() => {
  // jsdom has no layout: record the scroll instead.
  Element.prototype.scrollIntoView = scrolled
})

afterEach(() => {
  vi.restoreAllMocks()
  scrolled.mockClear()
  document.body.innerHTML = ''
})

describe('the Clássica style', () => {
  it('is the registry entry for motos_cruiser_2, with the owner-colour header and its own home', () => {
    const entry = presentationFor('motos_cruiser_2')

    expect(entry?.key).toBe('motos_cruiser_2')
    expect(entry?.header).toBe('brand')
    expect(entry?.home).toBe(Home)
  })

  it('is what StoreHome draws for its key', () => {
    expect(mount(StoreHome, { props: props() }).findComponent(Home).exists()).toBe(true)
  })

  it('draws an owner-colour header with white text on an ivory ground', () => {
    const entry = presentationFor('motos_cruiser_2')
    const roles = entry === undefined ? {} : roleVariables(entry, 'vinho')

    expect(roles).toMatchObject({ '--store-header-ink': '#FFFFFF', '--store-ground': '#F7F3EA' })
    expect(roles['--store-header-bg']).toBe(roles['--store-accent'])
  })
})

describe('ClassicaHome on a wide page', () => {
  it('shows the rail, the hero, the fit bar, both buttons, the item tiles, the order column, tracking and Sobre a loja', async () => {
    const home = await mountHome()

    expect(home.findAll('h2').map((heading) => heading.text())).toEqual([
      'Catálogo de peças',
      'Estrada, estilo e personalização',
      'Monte o seu',
      'Seu pedido',
      'Acompanhar pedido',
      'Sobre a loja',
    ])
    const column = home.get('nav.classica__rail--column')
    expect(column.attributes('aria-labelledby')).toBe(column.get('h2').attributes('id'))
    expect(home.get('section[aria-label="Moto"]').text()).toContain('Moto: CG 160')
    expect(home.findAll('article.item-card--tile')).toHaveLength(2)
    expect(home.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
    expect(home.text()).toContain('Seg a sex, 9h às 18h')
  })

  it('lists the categories that have an item, then "Kits prontos", under the store\'s own word for items', async () => {
    const rail = (await mountHome({ page: storePage({ words: { ...words, items: 'Módulos' } }) })).get('nav.classica__rail--column')

    expect(rail.get('h2').text()).toBe('Catálogo de módulos')
    expect(rail.findAll('li').map((entry) => entry.text())).toEqual(['Escapamentos', 'Bancos', 'Kits prontos'])
  })

  it('narrows the grid to the chosen category, shows it pressed and scrolls to the grid', async () => {
    const home = await mountHome()

    await home.get('nav.classica__rail--column').findAll('button').find((entry) => entry.text() === 'Bancos')?.trigger('click')
    await home.vm.$nextTick()

    expect(home.findAll('article h3').map((name) => name.text())).toEqual(['Banco'])
    expect(home.get('nav.classica__rail--column button[aria-pressed="true"]').text()).toBe('Bancos')
    expect(scrolled).toHaveBeenCalledTimes(1)
  })

  it('links "Kits prontos" and keeps the click in the page', async () => {
    const home = await mountHome()
    const link = home.get('nav.classica__rail--column a')

    expect(link.attributes('href')).toBe('/?secao=kits')
    await link.trigger('click', { button: 0 })
    expect(home.emitted('navigate')).toEqual([['kits']])
  })

  it('offers "Monte o seu" in the rail on the kits view, where there are no categories to pick', async () => {
    const rail = (await mountHome({ view: 'kits' })).get('nav.classica__rail--column')

    expect(rail.findAll('li').map((entry) => entry.text())).toEqual(['Kits prontos', 'Monte o seu'])
    expect(rail.get('a[aria-current="page"]').text()).toBe('Kits prontos')
  })

  it('draws no rail with one section and no category, and none before "Serve em" is answered', async () => {
    const kitsOnly = await mountHome({ page: storePage({ sections: { kits: true, build: false, tracking: false } }) })
    const asking = await mountHome({ fits: { selected: null, answered: false, nothingForSelected: false } })

    expect(kitsOnly.find('nav').exists()).toBe(false)
    expect(asking.find('nav').exists()).toBe(false)
    expect(asking.find('article').exists()).toBe(false)
    expect(asking.findAll('h2').map((heading) => heading.text())).toContain('Qual a sua moto?')
  })
})

describe('ClassicaHome on a phone', () => {
  it('draws the rail twice, a column and a disclosure, for the container query to show one', async () => {
    const home = await mountHome()

    expect(home.findAll('nav')).toHaveLength(2)
    expect(home.findAll('nav.classica__rail--column')).toHaveLength(1)
    expect(home.findAll('nav.classica__rail--disclosure')).toHaveLength(1)
    expect(home.get('nav.classica__rail--column h2').text()).toBe('Catálogo de peças')
    expect(home.get('nav.classica__rail--disclosure').find('h2').exists()).toBe(false)
  })

  it('makes the disclosure a native one with the title as its summary, above the hero', async () => {
    const home = await mountHome()
    const details = home.get('details')

    expect(details.get('summary').text()).toBe('Catálogo de peças')
    expect(details.attributes('open')).toBeUndefined()
    expect(home.html().indexOf('<details')).toBeLessThan(home.html().indexOf('class="hero'))
  })

  it('closes the disclosure after a choice and narrows the grid', async () => {
    const home = await mountHome()
    const details = home.get('details')

    details.element.open = true
    await details.trigger('toggle')
    expect(home.get('details').attributes('open')).toBeDefined()

    await home.get('details').findAll('button').find((entry) => entry.text() === 'Bancos')?.trigger('click')
    await home.vm.$nextTick()

    expect(home.get('details').attributes('open')).toBeUndefined()
    expect(home.findAll('article h3').map((name) => name.text())).toEqual(['Banco'])
    expect(home.get('nav.classica__rail--column button[aria-pressed="true"]').text()).toBe('Bancos')
  })
})

describe('ClassicaHome events', () => {
  it('passes up the item whose name is chosen, to open its detail', async () => {
    const home = await mountHome()

    await home.findAll('h3 button').find((trigger) => trigger.text() === 'Escapamento')?.trigger('click')

    expect(home.emitted('openItem')).toEqual([[exhaust]])
    expect(home.emitted('add')).toBeUndefined()
  })

  it('reports what the client does', async () => {
    const home = await mountHome()

    await home.get('button[aria-label="Adicionar Escapamento"]').trigger('click')
    await home.get('.hero a').trigger('click', { button: 0 })
    await button(home, 'Ver tudo')?.trigger('click')
    await home.findAll('a').find((link) => link.text() === 'Monte o seu')?.trigger('click', { button: 0 })
    await home.get('#acompanhar input').setValue('https://altarpm.encomendo.com.br/p/tok_1')
    await home.get('#acompanhar form').trigger('submit')

    expect(home.emitted('add')).toEqual([[exhaust]])
    expect(home.emitted('navigate')).toEqual([['build'], ['build']])
    expect(home.emitted('selectFits')).toEqual([[null]])
    expect(home.emitted('track')).toEqual([['tok_1']])
  })

  it('shows the kits on the kits view, and the catalog\'s failure with "Tentar de novo"', async () => {
    const kits = await mountHome({ view: 'kits' })
    expect(kits.findAll('h2').map((heading) => heading.text())).toContain('Kits prontos')
    expect(kits.find('article.item-card').exists()).toBe(false)

    const failed = await mountHome({ catalog: null, catalogState: { loading: false, error: 'O servidor não respondeu.' } })
    await button(failed, 'Tentar de novo')?.trigger('click')
    expect(failed.get('[role="alert"]').text()).toContain('O servidor não respondeu.')
    expect(failed.emitted('retryCatalog')).toHaveLength(1)
    const loading = await mountHome({ catalog: null, catalogState: { loading: true, error: null } })
    expect(loading.get('[role="status"]').text()).toBe('Carregando a loja…')
    // The order column does not wait for the catalog: the cart is already the client's.
    expect(failed.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
    expect(loading.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
  })

  it('marks the current path with aria-current, never with a filled class', async () => {
    const home = await mountHome()
    const paths = home.findAll('ul.classica__paths a')

    expect(paths.map((link) => link.text())).toEqual(['Kits prontos', 'Monte o seu'])
    expect(paths.map((link) => link.attributes('aria-current'))).toEqual([undefined, 'page'])
    expect(home.find('.classica__path--primary').exists()).toBe(false)
  })
})
