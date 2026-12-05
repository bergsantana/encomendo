import type { StoreCatalog, StoreItem, StorePage } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import { plainClick, type StoreHomeProps } from './homeContract'
import PadraoHome from './PadraoHome.vue'
import StoreHome from './StoreHome.vue'

const fake = vi.hoisted(() => ({ received: [] as Record<string, unknown>[] }))

vi.mock('./registry', async () => {
  const { defineComponent: define, h: render } = await import('vue')
  // A style composition that reports every event of the contract once, so StoreHome's relay can be checked.
  const Styled = define({
    props: ['page', 'catalog', 'catalogState', 'fits', 'view', 'cart', 'links', 'trackingHost'],
    emits: ['selectFits', 'openKit', 'add', 'change', 'openItem', 'navigate', 'track', 'retryCatalog'],
    setup(props, { emit }) {
      fake.received.push({ ...props })
      return () =>
        render('button', {
          class: 'styled',
          onClick: () => {
            emit('selectFits', 'v-1')
            emit('openKit', 'kit-1')
            emit('add', { id: 'it-1' })
            emit('change', { id: 'it-1' }, 2)
            emit('openItem', { id: 'it-1' })
            emit('navigate', 'order')
            emit('track', 'tok_1')
            emit('retryCatalog')
          },
        })
    },
  })
  return { presentationFor: (key: string | undefined) => (key === 'motos_sport' ? { key, home: Styled, header: 'graphite', loadFont: () => Promise.resolve() } : undefined) }
})

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const mirror: StoreItem = { id: 'it-1', name: 'Espelho retrovisor', categoryId: 'cat-1', price: brl(8000), priceOnRequest: false, readyDays: 4, fitsValueIds: [], options: [], photos: [] }
const catalog: StoreCatalog = {
  categories: [{ id: 'cat-1', name: 'Retrovisores' }],
  items: [mirror],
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
      items: [{ itemId: 'it-1', name: 'Banco', quantity: 1, unitPrice: brl(90000), readyDays: 8, swappable: false, alternatives: [], options: [] }],
    },
  ],
}
const filter = { attributeId: 'at-1', name: 'Moto', question: 'Qual a sua moto?', values: [{ id: 'v-1', label: 'CG 160' }] }

function storePage(overrides: Partial<StorePage> = {}): StorePage {
  return {
    published: true,
    takesOrders: true,
    name: 'Alta RPM',
    words,
    colour: 'azul',
    sections: { kits: true, build: true, tracking: true },
    info: { hours: 'Seg a sex', pickupAddress: 'Rua das Flores, 10', extra: [] },
    ...overrides,
  }
}

function homeProps(overrides: Partial<StoreHomeProps> = {}): StoreHomeProps {
  return {
    page: storePage(),
    catalog,
    catalogState: { loading: false, error: null },
    fits: { selected: null, answered: false, nothingForSelected: false },
    view: 'home',
    cart: { quantities: {}, readyNow: {}, quote: null, quoting: false, count: 0 },
    links: { kits: '/?secao=kits', build: '/monte', order: '/pedido' },
    trackingHost: 'altarpm.encomendo.com.br',
    ...overrides,
  }
}

const home = (overrides: Partial<StoreHomeProps> = {}) => mount(StoreHome, { props: homeProps(overrides) })
const textButton = (wrapper: ReturnType<typeof home>, name: string) => wrapper.findAll('button').find((button) => button.text() === name)

describe('StoreHome', () => {
  it.each([undefined, 'nope', 'constructor', '__proto__'])('draws Padrão for the key %j', (key) => {
    const wrapper = home({ page: storePage({ presentationKey: key as StorePage['presentationKey'] }) })

    expect(wrapper.findComponent(PadraoHome).exists()).toBe(true)
    expect(wrapper.find('.styled').exists()).toBe(false)
  })

  it('is the store size container, around the composition only', () => {
    const wrapper = home()

    expect(wrapper.classes()).toEqual(['store-home'])
    expect(wrapper.element.children).toHaveLength(1)
  })

  it('draws the style of a known key with the same props, and passes every event up', async () => {
    fake.received.length = 0
    const props = homeProps({ page: storePage({ presentationKey: 'motos_sport' }) })
    const wrapper = mount(StoreHome, { props })

    expect(wrapper.findComponent(PadraoHome).exists()).toBe(false)
    expect(fake.received[0]).toEqual(props)
    await wrapper.get('.styled').trigger('click')

    expect(wrapper.emitted('selectFits')).toEqual([['v-1']])
    expect(wrapper.emitted('openKit')).toEqual([['kit-1']])
    expect(wrapper.emitted('add')).toEqual([[{ id: 'it-1' }]])
    expect(wrapper.emitted('change')).toEqual([[{ id: 'it-1' }, 2]])
    expect(wrapper.emitted('openItem')).toEqual([[{ id: 'it-1' }]])
    expect(wrapper.emitted('navigate')).toEqual([['order']])
    expect(wrapper.emitted('track')).toEqual([['tok_1']])
    expect(wrapper.emitted('retryCatalog')).toEqual([[]])
  })
})

describe('PadraoHome through StoreHome', () => {
  it('shows the two choices as links, the tracking box and Sobre a loja, in that order', () => {
    const wrapper = home()

    const links = wrapper.findAll('a.home__choice')
    expect(links.map((link) => link.attributes('href'))).toEqual(['/?secao=kits', '/monte'])
    expect(links[0]?.attributes('aria-current')).toBeUndefined()
    expect(links[1]?.text()).toContain('Escolha peça por peça.')
    expect(wrapper.findAll('h2').map((heading) => heading.text())).toEqual(['Acompanhar pedido', 'Sobre a loja'])
    expect(wrapper.find('#sobre').exists()).toBe(true)
  })

  it('stays in the page on a plain click of a choice, and leaves any other click to the browser', async () => {
    const wrapper = home()
    const build = wrapper.get('a[href="/monte"]')

    await build.trigger('click', { button: 0 })
    await build.trigger('click', { button: 0, metaKey: true })
    await build.trigger('click', { button: 1 })
    await wrapper.get('a[href="/?secao=kits"]').trigger('click', { button: 0 })

    expect(wrapper.emitted('navigate')).toEqual([['build'], ['kits']])
  })

  it('adds the kits beside the choices in the kits view, and passes "Ver kit" up', async () => {
    const wrapper = home({ view: 'kits' })

    expect(wrapper.get('a[href="/?secao=kits"]').attributes('aria-current')).toBe('page')
    await wrapper.get('button[aria-label="Ver kit Kit Touring"]').trigger('click')
    expect(wrapper.emitted('openKit')).toEqual([['kit-1']])
  })

  it('opens the one section directly when only Monte o seu is on, and passes the item events up', async () => {
    const wrapper = home({ page: storePage({ sections: { kits: false, build: true, tracking: false } }), cart: { quantities: { 'it-1': 1 }, readyNow: {}, quote: null, quoting: false, count: 1 } })

    expect(wrapper.find('a.home__choice').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Acompanhar pedido')
    await wrapper.get('button[aria-label="Aumentar Espelho retrovisor"]').trigger('click')
    expect(wrapper.emitted('change')).toEqual([[mirror, 2]])
  })

  it('passes up "Adicionar" from Monte o seu', async () => {
    const wrapper = home({ page: storePage({ sections: { kits: false, build: true, tracking: false } }) })

    await wrapper.get('button[aria-label="Adicionar Espelho retrovisor"]').trigger('click')
    expect(wrapper.emitted('add')).toEqual([[mirror]])
  })

  it('passes up the item whose name is chosen, to open its detail', async () => {
    const wrapper = home({ page: storePage({ sections: { kits: false, build: true, tracking: false } }) })

    await wrapper.get('h3 button').trigger('click')
    expect(wrapper.emitted('openItem')).toEqual([[mirror]])
    expect(wrapper.emitted('add')).toBeUndefined()
  })

  it('opens the kits directly when only Kits prontos is on, naming the chosen value when there is none', () => {
    const wrapper = home({
      page: storePage({ filter, sections: { kits: true, build: false, tracking: false } }),
      catalog: { ...catalog, kits: [], items: [] },
      fits: { selected: 'v-1', answered: true, nothingForSelected: true },
    })

    expect(wrapper.text()).toContain('Nenhum kit para CG 160.')
  })

  it('asks "Serve em" first, shows nothing to buy until answered, and passes the answer up', async () => {
    const wrapper = home({ page: storePage({ filter }) })

    expect(wrapper.text()).toContain('Qual a sua moto?')
    expect(wrapper.find('a.home__choice').exists()).toBe(false)
    await textButton(wrapper, 'CG 160')?.trigger('click')
    await textButton(wrapper, 'Ver tudo')?.trigger('click')
    expect(wrapper.emitted('selectFits')).toEqual([['v-1'], [null]])
  })

  it('says it is loading, and offers "Tentar de novo" on a failed read', async () => {
    expect(home({ catalog: null, catalogState: { loading: true, error: null } }).get('[role="status"]').text()).toBe('Carregando a loja…')

    const failed = home({ catalog: null, catalogState: { loading: false, error: 'O servidor não respondeu.' } })
    expect(failed.get('[role="alert"]').text()).toContain('O servidor não respondeu.')
    await textButton(failed, 'Tentar de novo')?.trigger('click')
    expect(failed.emitted('retryCatalog')).toEqual([[]])
  })

  it('passes up the token pasted in Acompanhar pedido, for its own host only', async () => {
    const wrapper = home()

    await wrapper.get('#acompanhar input').setValue('altarpm.encomendo.com.br/p/tok_abc123')
    await wrapper.get('#acompanhar form').trigger('submit')
    expect(wrapper.emitted('track')).toEqual([['tok_abc123']])
  })

  it('shows no section of an unpublished page', () => {
    const wrapper = home({ page: storePage({ published: false, sections: undefined, info: undefined }) })

    expect(wrapper.find('a.home__choice').exists()).toBe(false)
    expect(wrapper.find('#acompanhar').exists()).toBe(false)
  })
})

describe('plainClick', () => {
  it.each([
    [{ button: 0 }, true],
    [{ button: 1 }, false],
    [{ button: 0, ctrlKey: true }, false],
    [{ button: 0, shiftKey: true }, false],
    [{ button: 0, altKey: true }, false],
    [{ button: 0, metaKey: true }, false],
  ])('reads %j as %s', (init, want) => {
    expect(plainClick(new MouseEvent('click', init))).toBe(want)
  })

  it('leaves a click another handler took', () => {
    const event = new MouseEvent('click', { button: 0, cancelable: true })
    event.preventDefault()
    expect(plainClick(event)).toBe(false)
  })
})
