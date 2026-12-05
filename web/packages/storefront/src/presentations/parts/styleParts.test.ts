import type { StoreCategory, StoreItem, StorePage, StoreQuote, StoreWords } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import type { HomeCart, HomeLinks } from '../homeContract'
import CategoryTiles from './CategoryTiles.vue'
import FitBar from './FitBar.vue'
import { focalPosition, heroAction } from './hero'
import OrderAside from './OrderAside.vue'
import StoreHero from './StoreHero.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words: StoreWords = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const filter = { attributeId: 'at-1', name: 'Moto', question: 'Qual a sua moto?', values: [{ id: 'v-1', label: 'CG 160' }, { id: 'v-2', label: 'XRE 300' }] }
const links: HomeLinks = { kits: '/?secao=kits', build: '/monte', order: '/pedido' }

function page(overrides: Partial<StorePage> = {}): StorePage {
  return {
    published: true,
    takesOrders: true,
    name: 'Alta RPM',
    words,
    colour: 'laranja',
    sections: { kits: true, build: true, tracking: true },
    info: { description: 'Peças e kits para a sua moto.', extra: [] },
    presentationKey: 'motos_cruiser_1',
    hero: {},
    ...overrides,
  }
}

function item(id: string, categoryId: string, photo?: string): StoreItem {
  return { id, name: `Item ${id}`, categoryId, price: brl(1000), priceOnRequest: false, readyDays: 3, fitsValueIds: [], options: [], photos: photo === undefined ? [] : [{ url: photo }] }
}

afterEach(() => {
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

describe('focalPosition', () => {
  it('is the centre without a point', () => {
    expect(focalPosition(undefined)).toBe('50% 50%')
  })

  it('keeps each axis inside 0 to 100 and rounds it', () => {
    expect(focalPosition({ x: 20, y: 75 })).toBe('20% 75%')
    expect(focalPosition({ x: -10, y: 140 })).toBe('0% 100%')
    expect(focalPosition({ x: 33.6, y: Number.NaN })).toBe('34% 50%')
  })
})

describe('heroAction', () => {
  it('labels each target with its fixed words, and the fit with the store question', () => {
    expect(heroAction(page({ hero: { cta: 'kits' } }))).toEqual({ target: 'kits', label: 'Ver kits prontos' })
    expect(heroAction(page({ hero: { cta: 'build' } }))).toEqual({ target: 'build', label: 'Monte o seu' })
    expect(heroAction(page({ hero: { cta: 'fit' }, filter }))).toEqual({ target: 'fit', label: 'Qual a sua moto?' })
  })

  it('drops a target whose section or filter is off, and has none without a target', () => {
    expect(heroAction(page({ hero: { cta: 'kits' }, sections: { kits: false, build: true, tracking: false } }))).toBeUndefined()
    expect(heroAction(page({ hero: { cta: 'build' }, sections: undefined }))).toBeUndefined()
    expect(heroAction(page({ hero: { cta: 'fit' } }))).toBeUndefined()
    expect(heroAction(page())).toBeUndefined()
  })
})

describe('StoreHero', () => {
  it('shows the store name and description when the hero has no title or text', () => {
    const hero = mount(StoreHero, { props: { page: page(), links } })

    expect(hero.get('h2').text()).toBe('Alta RPM')
    expect(hero.text()).toContain('Peças e kits para a sua moto.')
    expect(hero.find('a').exists()).toBe(false)
    expect(hero.find('button').exists()).toBe(false)
  })

  it('shows the saved title and text as text, never as HTML', () => {
    const hero = mount(StoreHero, { props: { page: page({ hero: { title: '<b>Sua moto</b>', text: '<img src=x onerror=alert(1)>' } }), links } })

    expect(hero.get('h2').text()).toBe('<b>Sua moto</b>')
    expect(hero.find('b').exists()).toBe(false)
    expect(hero.find('img').exists()).toBe(false)
  })

  it('frames the cover on the saved point, clamped', () => {
    const hero = mount(StoreHero, { props: { page: page({ cover: { url: '/api/v1/store/photos/cover' }, hero: { focalPoint: { x: 120, y: 30 } } }), links } })

    const photo = hero.get('img')
    expect(photo.attributes('src')).toBe('/api/v1/store/photos/cover')
    expect(photo.attributes('alt')).toBe('')
    expect(photo.attributes('style')).toContain('object-position: 100% 30%')
    expect(hero.classes()).toContain('hero--photo')
  })

  it.each(['javascript:alert(1)', 'data:image/png;base64,AAAA', 'http://evil.example/cover.jpg'])('refuses the cover %s and draws the flat block', (url) => {
    // An http address is refused on the https page of production; local development's http page accepts it (safeUrl).
    vi.stubGlobal('location', { protocol: 'https:' })
    const hero = mount(StoreHero, { props: { page: page({ cover: { url } }), links } })

    expect(hero.find('img').exists()).toBe(false)
    expect(hero.classes()).toContain('hero--flat')
  })

  it('links "Ver kits prontos" and "Monte o seu", and emits navigate on a plain click only', async () => {
    const kits = mount(StoreHero, { props: { page: page({ hero: { cta: 'kits' } }), links } })
    const link = kits.get('a')
    expect(link.text()).toBe('Ver kits prontos')
    expect(link.attributes('href')).toBe('/?secao=kits')
    await link.trigger('click', { button: 0 })
    await link.trigger('click', { button: 0, ctrlKey: true })
    expect(kits.emitted('navigate')).toEqual([['kits']])

    const build = mount(StoreHero, { props: { page: page({ hero: { cta: 'build' } }), links } })
    expect(build.get('a').attributes('href')).toBe('/monte')
    await build.get('a').trigger('click', { button: 0 })
    expect(build.emitted('navigate')).toEqual([['build']])
  })

  it('asks the store question on the fit button, which emits fit', async () => {
    const hero = mount(StoreHero, { props: { page: page({ hero: { cta: 'fit' }, filter }), links } })

    await hero.get('button').trigger('click')
    expect(hero.get('button').text()).toBe('Qual a sua moto?')
    expect(hero.emitted('fit')).toHaveLength(1)
  })

  it('leaves the fit button out when the style puts the fit control in the hero itself', () => {
    const hero = mount(StoreHero, { props: { page: page({ hero: { cta: 'fit' }, filter }), links }, slots: { aside: '<select aria-label="Qual a sua moto?"></select>' } })

    expect(hero.find('button.hero__action').exists()).toBe(false)
    expect(hero.find('a.hero__action').exists()).toBe(false)
    expect(hero.find('select').exists()).toBe(true)
    // Kits and build buttons stay.
    const kits = mount(StoreHero, { props: { page: page({ hero: { cta: 'kits' }, filter }), links }, slots: { aside: '<select />' } })
    expect(kits.get('a.hero__action').text()).toBe('Ver kits prontos')
  })

  it('drops the button when its section is off', () => {
    const hero = mount(StoreHero, { props: { page: page({ hero: { cta: 'build' }, sections: { kits: true, build: false, tracking: false } }), links } })

    expect(hero.find('a').exists()).toBe(false)
  })
})

describe('FitBar', () => {
  const fits = (selected: string | null, answered = true, nothingForSelected = false) => ({ selected, answered, nothingForSelected })

  it('is the first step before a choice', async () => {
    const bar = mount(FitBar, { props: { filter, words, fits: fits(null, false) } })

    expect(bar.get('h2').text()).toBe('Qual a sua moto?')
    await bar.findAll('button').find((button) => button.text() === 'XRE 300')?.trigger('click')
    expect(bar.emitted('selectFits')).toEqual([['v-2']])
  })

  it('shrinks to "{Serve em}: {valor}" with "Alterar" and "Ver tudo" after a choice', async () => {
    const bar = mount(FitBar, { props: { filter, words, fits: fits('v-1') } })

    expect(bar.get('p').text()).toBe('Moto: CG 160')
    expect(bar.find('h2').exists()).toBe(false)
    await bar.findAll('button').find((button) => button.text() === 'Ver tudo')?.trigger('click')
    expect(bar.emitted('selectFits')).toEqual([[null]])
  })

  it('uses the filter name when the template has no word for it, and says when nothing serves', () => {
    const bar = mount(FitBar, { props: { filter, words: { ...words, fits: null }, fits: fits('v-1', true, true) } })

    expect(bar.text()).toContain('Moto: CG 160')
    expect(bar.get('[role="status"]').text()).toBe('Nada para CG 160 ainda. Veja tudo ou fale com a loja.')
  })

  it('opens the step again on "Alterar", focuses its first value, and shrinks after the choice', async () => {
    const bar = mount(FitBar, { props: { filter, words, fits: fits('v-1') }, attachTo: document.body })

    await bar.findAll('button').find((button) => button.text() === 'Alterar')?.trigger('click')
    await bar.vm.$nextTick()
    expect(bar.get('h2').text()).toBe('Qual a sua moto?')
    expect(document.activeElement?.textContent?.trim()).toBe('CG 160')

    await bar.findAll('button').find((button) => button.text() === 'XRE 300')?.trigger('click')
    expect(bar.emitted('selectFits')).toEqual([['v-2']])
    expect(bar.find('h2').exists()).toBe(false)
  })

  it('focuses its first control on focus()', () => {
    const bar = mount(FitBar, { props: { filter, words, fits: fits('v-1') }, attachTo: document.body })

    bar.vm.focus()
    expect(document.activeElement?.textContent?.trim()).toBe('Alterar')
  })
})

describe('CategoryTiles', () => {
  const categories: StoreCategory[] = [
    { id: 'c-1', name: 'Escapamentos' },
    { id: 'c-2', name: 'Bancos' },
    { id: 'c-3', name: 'Vazia' },
  ]

  it('draws one tile per category with items, from the first safe photo, else a text tile', async () => {
    const items = [item('a', 'c-1', 'javascript:alert(1)'), item('b', 'c-1', '/api/v1/store/photos/b'), item('c', 'c-2', 'data:image/png;base64,AAAA')]
    const tiles = mount(CategoryTiles, { props: { categories, items, selected: 'c-2' } })

    const buttons = tiles.findAll('button')
    expect(buttons.map((button) => button.text())).toEqual(['Escapamentos', 'Bancos'])
    expect(buttons[0]?.get('img').attributes('src')).toBe('/api/v1/store/photos/b')
    expect(buttons[1]?.find('img').exists()).toBe(false)
    expect(buttons[1]?.attributes('aria-pressed')).toBe('true')
    expect(buttons[0]?.attributes('aria-pressed')).toBe('false')

    await buttons[0]?.trigger('click')
    expect(tiles.emitted('choose')).toEqual([['c-1']])
  })

  it('shows at most eight tiles, and nothing when no category has an item', () => {
    const many = Array.from({ length: 10 }, (_, index) => ({ id: `c-${index}`, name: `Categoria ${index}` }))
    const items = many.map((category) => item(category.id, category.id))

    expect(mount(CategoryTiles, { props: { categories: many, items, selected: null } }).findAll('button')).toHaveLength(8)
    expect(mount(CategoryTiles, { props: { categories, items: [], selected: null } }).find('ul').exists()).toBe(false)
  })
})

describe('OrderAside', () => {
  const quote: StoreQuote = {
    lines: [{ price: brl(149000), items: [{ name: 'Escapamento', quantity: 1, unitPrice: brl(149000), options: [], readyNow: false }] }],
    total: brl(149000),
    deposit: brl(44700),
    depositPercent: 30,
    noDepositDue: false,
    readyBy: '2026-12-18',
    freightToAgree: true,
  }
  const cart = (overrides: Partial<HomeCart> = {}): HomeCart => ({ quantities: {}, readyNow: {}, quote: null, quoting: false, count: 0, ...overrides })
  const sections = { kits: true, build: true, tracking: false }

  it('says the order is empty, with no link to it', () => {
    const aside = mount(OrderAside, { props: { cart: cart(), sections, orderHref: '/pedido' } })

    expect(aside.get('h2').text()).toBe('Seu pedido')
    expect(aside.text()).toContain('Seu pedido está vazio.')
    expect(aside.find('a').exists()).toBe(false)
    expect(aside.find('button').exists()).toBe(false)
  })

  it('shows the quote without "Remover" or "Continuar", and links "Ver pedido"', async () => {
    const aside = mount(OrderAside, { props: { cart: cart({ quote, count: 1 }), sections, orderHref: '/pedido' } })
    const text = aside.text().replaceAll(' ', ' ')

    expect(text).toContain('Escapamento')
    expect(text).toContain('R$ 1.490,00')
    expect(text).toContain('Sinal para confirmar')
    expect(text).toContain('Pronto até')
    expect(text).toContain('Se o sinal for pago hoje.')
    expect(text).not.toContain('Frete a combinar')
    expect(aside.findAll('button')).toHaveLength(0)

    const open = aside.get('a')
    expect(open.text()).toBe('Ver pedido')
    expect(open.attributes('href')).toBe('/pedido')
    await open.trigger('click', { button: 0 })
    await open.trigger('click', { button: 1 })
    expect(aside.emitted('navigate')).toEqual([['order']])
  })

  it('says the total is being updated before the first quote and while requoting', () => {
    expect(mount(OrderAside, { props: { cart: cart({ count: 1 }), sections, orderHref: '/pedido' } }).text()).toContain('Atualizando o total…')
    expect(mount(OrderAside, { props: { cart: cart({ quote, count: 1, quoting: true }), sections, orderHref: '/pedido' } }).text()).toContain('Atualizando o total…')
  })
})
