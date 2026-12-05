import type { StoreCatalog, StoreItem, StorePage } from '@encomendo/api'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import type { StoreHomeProps } from '../homeContract'
import { presentationFor } from '../registry'
import StoreHome from '../StoreHome.vue'
import Home from './Home.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const filter = {
  attributeId: 'at-1',
  name: 'Moto',
  question: 'Qual a sua moto?',
  values: [
    { id: 'v-1', label: 'CG 160' },
    { id: 'v-2', label: 'XRE 300' },
  ],
}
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
      singleItemsTotal: brl(100000),
      discount: brl(10000),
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
    colour: 'vinho',
    sections: { kits: true, build: true, tracking: true },
    info: { description: 'Peças e kits para a sua moto.', hours: 'Seg a sex, 9h às 18h', extra: [] },
    presentationKey: 'motos_sport',
    hero: { title: 'Performance para sua moto', cta: 'fit' },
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

const button = (root: ParentNode, name: string) => [...root.querySelectorAll('button')].find((found) => found.textContent?.trim() === name)
const names = (home: ReturnType<typeof mount>) => home.findAll('article h3').map((name) => name.text())

beforeEach(() => {
  // jsdom has no layout, so no scrolling.
  Element.prototype.scrollIntoView = () => undefined
})

afterEach(() => {
  document.body.innerHTML = ''
})

describe('the Esportiva style', () => {
  it('is the registry entry for motos_sport: graphite header, Vinho suggested, its own home', () => {
    const entry = presentationFor('motos_sport')

    expect(entry?.key).toBe('motos_sport')
    expect(entry?.header).toBe('graphite')
    expect(entry?.suggestedColour).toBe('vinho')
    expect(entry?.home).toBe(Home)
  })

  it('is what StoreHome draws for its key', () => {
    expect(mount(StoreHome, { props: props() }).findComponent(Home).exists()).toBe(true)
  })

  it('loads its display face from a static import', async () => {
    await expect(presentationFor('motos_sport')?.loadFont()).resolves.toBeDefined()
  })
})

describe('the fit select in the hero', () => {
  it('is labelled with the store\'s question, offers "Escolha" then the values and shows the answer', () => {
    const home = mount(Home, { props: props() })
    const select = home.get('.hero select')

    expect(home.get('.hero label').text()).toBe('Qual a sua moto?')
    expect(select.findAll('option').map((option) => option.text())).toEqual(['Escolha', 'CG 160', 'XRE 300'])
    expect((select.element as HTMLSelectElement).value).toBe('v-1')
    expect(home.get('.hero').text()).toContain('Mostramos só o que serve para CG 160.')
  })

  it('reports a chosen value, and "Escolha" as "Ver tudo"', async () => {
    const home = mount(Home, { props: props() })

    await home.get('.hero select').setValue('v-2')
    await home.get('.hero select').setValue('')

    expect(home.emitted('selectFits')).toEqual([['v-2'], [null]])
  })

  it('moves focus to the select from "Alterar", draws no hero fit button, and keeps "Ver tudo" apart', async () => {
    const home = mount(Home, { props: props(), attachTo: document.body })
    const select = home.get('.hero select').element

    button(home.element, 'Alterar')?.focus()
    expect(document.activeElement).not.toBe(select)
    await home.findAll('.hero button').find((found) => found.text() === 'Alterar')?.trigger('click')
    expect(document.activeElement).toBe(select)

    // The select is the fit control: the hero draws no second button with the same name.
    expect(home.findAll('.hero button').some((found) => found.text() === 'Qual a sua moto?')).toBe(false)

    await home.findAll('.hero button').find((found) => found.text() === 'Ver tudo')?.trigger('click')
    expect(home.emitted('selectFits')).toEqual([[null]])
  })

  it('asks before showing anything to buy, with "Ver tudo" as the way to skip, and says when nothing fits', async () => {
    const asking = mount(Home, { props: props({ fits: { selected: null, answered: false, nothingForSelected: false } }) })

    expect(asking.find('article').exists()).toBe(false)
    expect(asking.find('aside').exists()).toBe(false)
    expect(asking.findAll('.hero button').map((found) => found.text())).toEqual(['Ver tudo'])
    await asking.findAll('.hero button')[0]?.trigger('click')
    expect(asking.emitted('selectFits')).toEqual([[null]])

    const empty = mount(Home, { props: props({ fits: { selected: 'v-2', answered: true, nothingForSelected: true } }) })
    expect(empty.get('[role="status"]').text()).toBe('Nada para XRE 300 ainda. Veja tudo ou fale com a loja.')
  })

  it('offers neither "Alterar" nor a hint after "Ver tudo"', () => {
    const home = mount(Home, { props: props({ fits: { selected: null, answered: true, nothingForSelected: false } }) })

    expect(home.findAll('.hero button')).toHaveLength(0)
    expect(home.get('.hero').text()).not.toContain('Mostramos')
    expect(home.findAll('article')).toHaveLength(2)
  })

  it('is left out when the page has no filter, and stands in the page when there is no hero', () => {
    expect(mount(Home, { props: props({ page: storePage({ filter: undefined, hero: { cta: 'build' } }) }) }).find('select').exists()).toBe(false)

    const bare = mount(Home, { props: props({ page: storePage({ hero: undefined }) }) })
    expect(bare.find('.hero').exists()).toBe(false)
    expect(bare.get('label').text()).toBe('Qual a sua moto?')
    expect(bare.find('select').exists()).toBe(true)
  })
})

describe('the category strip', () => {
  it('scrolls on its own and holds "Todas" and each category, with a thumbnail only when there is a photo', () => {
    const home = mount(Home, { props: props() })
    const strip = home.get('ul[aria-label="Categorias"]')

    expect(strip.findAll('button').map((found) => found.text())).toEqual(['Todas', 'Escapamentos', 'Bancos'])
    expect(strip.findAll('img').map((img) => img.attributes('src'))).toEqual(['/api/v1/store/photos/ex'])
    expect(strip.get('button[aria-pressed="true"]').text()).toBe('Todas')
  })

  it('narrows the grid to the chosen category and back', async () => {
    const home = mount(Home, { props: props() })
    const segment = (name: string) => home.findAll('ul[aria-label="Categorias"] button').find((found) => found.text() === name)

    await segment('Bancos')?.trigger('click')
    expect(names(home)).toEqual(['Banco'])
    expect(segment('Bancos')?.attributes('aria-pressed')).toBe('true')
    await segment('Todas')?.trigger('click')
    expect(names(home)).toEqual(['Escapamento', 'Banco'])
  })

  it('is drawn only for "Monte o seu"', () => {
    expect(mount(Home, { props: props({ view: 'kits' }) }).find('ul[aria-label="Categorias"]').exists()).toBe(false)
  })
})

describe('the catalog and its filters', () => {
  it('passes up the item whose name is chosen, to open its detail', async () => {
    const home = mount(Home, { props: props() })

    await home.findAll('h3 button').find((trigger) => trigger.text() === 'Escapamento')?.trigger('click')

    expect(home.emitted('openItem')).toEqual([[exhaust]])
    expect(home.emitted('add')).toBeUndefined()
  })

  it('draws compact rows, with the controls\' own words, and no chips of its own', async () => {
    const home = mount(Home, { props: props() })

    expect(home.findAll('article.item-card--row')).toHaveLength(2)
    expect(home.find('.build__chips').exists()).toBe(false)
    expect(home.get('button[aria-label="Adicionar Escapamento"]').text()).toBe('Adicionar')
    expect(home.find('button[aria-label="Aumentar Banco"]').exists()).toBe(true)
    await home.get('button[aria-label="Adicionar Escapamento"]').trigger('click')
    await home.get('button[aria-label="Aumentar Banco"]').trigger('click')
    expect(home.emitted('add')).toEqual([[exhaust]])
    expect(home.emitted('change')).toEqual([[seat, 2]])
  })

  it('has a filter column with the categories and the search, and the search narrows the grid', async () => {
    const home = mount(Home, { props: props() })
    const column = home.get('aside[aria-label="Filtros"]')

    expect(column.findAll('h3').map((title) => title.text())).toEqual(['Categorias', 'Filtrar'])
    expect(column.findAll('li button').map((found) => found.text())).toEqual(['Todas', 'Escapamentos', 'Bancos'])
    // The column comes after the catalog in reading order: its headings never precede "Monte o seu".
    const order = home.findAll('h2, h3').map((heading) => heading.text())
    expect(order.indexOf('Monte o seu')).toBeLessThan(order.indexOf('Categorias'))
    await column.get('input').setValue('banc')
    expect(names(home)).toEqual(['Banco'])
    await column.findAll('li button')[1]?.trigger('click')
    expect(home.text()).toContain('Nada encontrado.')
  })

  it('lists only the categories that have an item, as the strip does', () => {
    const home = mount(Home, { props: props({ catalog: { ...catalog, categories: [...catalog.categories, { id: 'cat-3', name: 'Alforjes' }] } }) })

    expect(home.findAll('aside[aria-label="Filtros"] li button').map((found) => found.text())).toEqual(['Todas', 'Escapamentos', 'Bancos'])
    expect(home.findAll('ul[aria-label="Categorias"] button').map((found) => found.text())).not.toContain('Alforjes')
  })

  it('marks the current path with aria-current, never with a filled class', () => {
    const home = mount(Home, { props: props() })

    expect(home.get('a[aria-current="page"]').text()).toBe('Monte o seu')
    expect(home.find('.sport__path--main').exists()).toBe(false)
  })

  it('draws the kits as rows on the kits view, with the paths and no filters', async () => {
    const home = mount(Home, { props: props({ view: 'kits' }) })

    expect(home.findAll('article.kit-card--row')).toHaveLength(1)
    expect(home.find('aside[aria-label="Filtros"]').exists()).toBe(false)
    expect(home.get('a[aria-current="page"]').text()).toBe('Kits prontos')
    await home.get('button[aria-label="Ver kit Kit Touring"]').trigger('click')
    await home.findAll('a').find((link) => link.text() === 'Monte o seu')?.trigger('click', { button: 0 })
    expect(home.emitted('openKit')).toEqual([['kit-1']])
    expect(home.emitted('navigate')).toEqual([['build']])
  })

  it('shows the order column, tracking and Sobre a loja', () => {
    const home = mount(Home, { props: props() })

    expect(home.findAll('h2').map((heading) => heading.text())).toEqual(['Performance para sua moto', 'Monte o seu', 'Seu pedido', 'Acompanhar pedido', 'Sobre a loja'])
    expect(home.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
  })

  it('opens the only section directly, with no paths, and tries the catalog again', async () => {
    const kitsOnly = mount(Home, { props: props({ page: storePage({ sections: { kits: true, build: false, tracking: false }, hero: {} }) }) })
    expect(kitsOnly.findAll('h2').map((heading) => heading.text())).toEqual(['Alta RPM', 'Kits prontos', 'Seu pedido', 'Sobre a loja'])
    expect(kitsOnly.find('ul.sport__paths').exists()).toBe(false)

    const failed = mount(Home, { props: props({ catalog: null, catalogState: { loading: false, error: 'O servidor não respondeu.' } }) })
    expect(failed.get('[role="alert"]').text()).toContain('O servidor não respondeu.')
    await failed.findAll('button').find((found) => found.text() === 'Tentar de novo')?.trigger('click')
    expect(failed.emitted('retryCatalog')).toHaveLength(1)
    const loading = mount(Home, { props: props({ catalog: null, catalogState: { loading: true, error: null } }) })
    expect(loading.get('[role="status"]').text()).toBe('Carregando a loja…')
    // The order column does not wait for the catalog: the cart is already the client's.
    expect(failed.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
    expect(loading.find('aside[aria-label="Resumo do pedido"]').exists()).toBe(true)
  })
})

describe('the Filtrar sheet', () => {
  /** frame is a store frame in the document, so the sheet has the place it escapes to. */
  function framed() {
    const frame = document.createElement('div')
    frame.className = 'enc-store'
    document.body.append(frame)
    return mount(Home, { props: props(), attachTo: frame })
  }
  const filtrar = (home: ReturnType<typeof mount>) => home.findAll('button').find((found) => found.text().startsWith('Filtrar'))
  const dialog = () => document.querySelector('[role="dialog"]')

  it('opens outside the page\'s size container, named "Filtros", with the same filters', async () => {
    const home = framed()

    expect(dialog()).toBeNull()
    await filtrar(home)?.trigger('click')
    await flushPromises()

    const sheet = dialog()
    expect(sheet?.getAttribute('aria-modal')).toBe('true')
    expect(sheet?.textContent).toContain('Filtros')
    expect([...(sheet?.querySelectorAll('li button') ?? [])].map((found) => found.textContent?.trim())).toEqual(['Todas', 'Escapamentos', 'Bancos'])
    expect(sheet?.querySelector('input')).not.toBeNull()
    // The page's root is the size container; the sheet is beside it, in the frame.
    expect(home.element.contains(sheet)).toBe(false)
    expect(sheet?.closest('.enc-store')).not.toBeNull()
  })

  it('falls back to the body without a frame', async () => {
    const home = mount(Home, { props: props(), attachTo: document.body })

    await filtrar(home)?.trigger('click')
    await flushPromises()
    expect(document.body.contains(dialog())).toBe(true)
    expect(home.element.contains(dialog())).toBe(false)
  })

  it('filters the list as it is touched and counts what is on', async () => {
    const home = framed()

    await filtrar(home)?.trigger('click')
    await flushPromises()
    button(dialog() as Element, 'Bancos')?.click()
    await flushPromises()

    expect(names(home)).toEqual(['Banco'])
    expect(filtrar(home)?.text()).toBe('Filtrar (1)')

    const field = dialog()?.querySelector('input') as HTMLInputElement
    field.value = 'esca'
    field.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(filtrar(home)?.text()).toBe('Filtrar (2)')
    expect(home.text()).toContain('Nada encontrado.')
  })

  it('closes with "Ver resultados", "Fechar" and Escape, and gives focus back to "Filtrar"', async () => {
    const home = framed()
    const opener = filtrar(home)?.element as HTMLElement

    for (const close of [() => button(dialog() as Element, 'Ver resultados')?.click(), () => button(dialog() as Element, 'Fechar')?.click(), () => dialog()?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))]) {
      opener.focus()
      await filtrar(home)?.trigger('click')
      await flushPromises()
      expect(dialog()).not.toBeNull()
      close()
      await flushPromises()
      expect(dialog()).toBeNull()
      expect(document.activeElement).toBe(opener)
    }
  })
})
