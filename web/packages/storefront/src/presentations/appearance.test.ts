import type { StoreCatalog, StoreItem, StorePage, StoreTheme } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { presetFor, themeVariables } from '../appearance/theme'
import type { StoreHomeProps } from './homeContract'
import StoreFrame from './StoreFrame.vue'
import StoreHome from './StoreHome.vue'

const brl = (cents: number) => ({ cents, currency: 'BRL' })
const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const inquiry = 'https://wa.me/5592991234567?text=Ol%C3%A1'
const seat: StoreItem = { id: 'it-2', name: 'Banco', categoryId: 'cat-2', price: brl(89000), priceOnRequest: false, readyDays: 12, fitsValueIds: [], options: [], photos: [] }
const quoted: StoreItem = { id: 'it-3', name: 'Escapamento sob medida', categoryId: 'cat-2', priceOnRequest: true, inquiryUrl: inquiry, readyDays: 12, fitsValueIds: [], options: [], photos: [] }
const catalog: StoreCatalog = {
  categories: [{ id: 'cat-2', name: 'Bancos' }],
  items: [seat, quoted],
  kits: [
    {
      id: 'kit-1',
      name: 'Kit Touring',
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
    ...overrides,
  }
}

function props(overrides: Partial<StoreHomeProps> = {}): StoreHomeProps {
  return {
    page: storePage(),
    catalog,
    catalogState: { loading: false, error: null },
    fits: { selected: null, answered: true, nothingForSelected: false },
    view: 'home',
    cart: { quantities: {}, readyNow: {}, quote: null, quoting: false, count: 0 },
    links: { kits: '/?secao=kits', build: '/monte', order: '/pedido' },
    trackingHost: 'altarpm.encomendo.com.br',
    ...overrides,
  }
}

const strip = {
  items: [
    { text: 'Atendimento por vídeo', kind: 'info' as const, icon: 'video' as const },
    { text: 'Acompanhe seu pedido', kind: 'link' as const, target: 'tracking' as const },
    { text: 'Ver a loja no Instagram', kind: 'button' as const, url: 'https://www.instagram.com/alta' },
  ],
}

/** styles are every layout a page can have: Padrão (no key) and the three styles. */
const styles: { name: string; key: StorePage['presentationKey'] }[] = [
  { name: 'Padrão', key: undefined },
  { name: 'Custom', key: 'motos_cruiser_1' },
  { name: 'Clássica', key: 'motos_cruiser_2' },
  { name: 'Esportiva', key: 'motos_sport' },
]

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn()
})
afterEach(() => {
  document.body.innerHTML = ''
})

describe.each(styles)('the strip, the banner button and the catalog in $name', ({ key }) => {
  const page = (overrides: Partial<StorePage> = {}) => storePage({ presentationKey: key, ...overrides })

  it('draws no strip without one, and the same page as before', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page() }) })

    expect(wrapper.find('[data-edit-group="faixa"]').exists()).toBe(false)
  })

  it('draws the strip with its three kinds: text, link and button', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ strip }) }), attachTo: document.body })

    const region = wrapper.get('[data-edit-group="faixa"]')
    expect(region.text()).toContain('Atendimento por vídeo')
    expect(region.findAll('a').map((a) => a.text())).toEqual(['Acompanhe seu pedido', 'Ver a loja no Instagram (abre em nova aba)'])
  })

  it('puts the strip under the hero when there is one, and before the catalog', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ strip, sections: { kits: false, build: true, tracking: true }, hero: key === undefined ? undefined : { cta: 'build' } }) }) })

    const html = wrapper.html()
    expect(html.indexOf('data-edit-group="faixa"')).toBeGreaterThan(-1)
    expect(html.indexOf('data-edit-group="faixa"')).toBeLessThan(html.indexOf('data-edit-group="catalogo"'))
    if (key !== undefined) expect(html.indexOf('data-edit-group="banner"')).toBeLessThan(html.indexOf('data-edit-group="faixa"'))
  })

  it('passes a click on a strip link up as section', async () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ strip }) }) })

    await wrapper.get('[data-edit-group="faixa"] a').trigger('click')
    expect(wrapper.emitted('section')).toEqual([['tracking']])
  })

  it('carries the anchors of the sections and the edit group of the catalog', () => {
    const build = mount(StoreHome, { props: props({ page: page({ sections: { kits: false, build: true, tracking: true } }) }) })
    const kits = mount(StoreHome, { props: props({ page: page({ sections: { kits: true, build: false, tracking: true } }) }) })

    expect(build.find('#monte-o-seu[data-edit-group="catalogo"]').exists()).toBe(true)
    expect(kits.find('#kits[data-edit-group="catalogo"]').exists()).toBe(true)
    expect(build.find('#acompanhar').exists()).toBe(true)
    expect(build.find('#sobre').exists()).toBe(true)
  })

  it('shows the price of the page\'s "Exibição de preços" on every card, and "sob consulta" without a buy button', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ sections: { kits: false, build: true, tracking: false } }) }) })

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).toContain('R$')
    expect(wrapper.findAll('button').filter((b) => b.attributes('aria-label') === 'Adicionar Escapamento sob medida')).toHaveLength(0)
    expect(wrapper.find('button[aria-label="Adicionar Banco"]').exists()).toBe(true)
    expect(wrapper.find('a[aria-label^="Consultar produto Escapamento sob medida"]').attributes('href')).toBe(inquiry)
  })

  it('hides every card price, but not the buy buttons, when the owner turns the price off', () => {
    const wrapper = mount(StoreHome, {
      props: props({
        page: page({ sections: { kits: false, build: true, tracking: false }, catalogDisplay: { priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true } }),
      }),
    })

    expect(wrapper.text()).toContain('Preço na revisão do pedido')
    expect(wrapper.text()).not.toContain('R$')
    expect(wrapper.find('button[aria-label="Adicionar Banco"]').exists()).toBe(true)
  })

  it('hides the kit price on the Kits prontos cards with it', () => {
    const wrapper = mount(StoreHome, {
      props: props({
        page: page({ sections: { kits: true, build: false, tracking: false }, catalogDisplay: { priority: 'cash', showCash: false, showInstallments: true, showInstallmentTotal: true } }),
      }),
    })

    expect(wrapper.text()).toContain('Kit Touring')
    expect(wrapper.text()).not.toContain('R$')
  })
})

describe.each(styles.slice(1))('the hero button in $name', ({ key }) => {
  const page = (hero: StorePage['hero']) => storePage({ presentationKey: key, hero, cover: { url: '/api/v1/store/photos/cover' } })

  it('says the owner\'s words and emits section for Acompanhar pedido, Sobre a loja and the footer', async () => {
    for (const [target, anchor] of [['tracking', '#acompanhar'], ['about', '#sobre'], ['footer', '#rodape']] as const) {
      const wrapper = mount(StoreHome, { props: props({ page: { ...page({ cta: target, label: 'Fale conosco' }), footer: { brand: true, social: [] } } }) })

      const link = wrapper.get('a.hero__action')
      expect(link.text()).toBe('Fale conosco')
      expect(link.attributes('href')).toBe(anchor)
      await link.trigger('click')
      expect(wrapper.emitted('section')).toEqual([[target]])
    }
  })

  it('reads the default words of the target without a label', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ cta: 'tracking' }) }) })

    expect(wrapper.get('a.hero__action').text()).toBe('Acompanhar pedido')
  })

  it('leaves the button out when its section is not on the page', () => {
    const wrapper = mount(StoreHome, { props: props({ page: page({ cta: 'footer' }) }) })

    expect(wrapper.find('.hero__action').exists()).toBe(false)
  })
})

describe('Padrão keeps the cover and takes no banner text', () => {
  it('draws no hero in Padrão even if the page carries one', () => {
    const wrapper = mount(StoreHome, { props: props({ page: storePage({ hero: { title: 'x', cta: 'kits' } }) }) })

    expect(wrapper.find('.hero').exists()).toBe(false)
  })
})

describe('StoreFrame with a theme', () => {
  const colours = presetFor('garagem')?.colours
  if (colours === undefined) throw new Error('the preset garagem is missing')
  const theme: StoreTheme = { preset: 'garagem', colours }

  it('sets the theme variables after the style\'s roles and the swatch, so they win', () => {
    const wrapper = mount(StoreFrame, { props: { colour: 'azul', presentationKey: 'motos_cruiser_1', theme } })

    const style = wrapper.attributes('style') ?? ''
    expect(style).toContain('--enc-ink: #F5F5F5')
    expect(style).toContain('--enc-primary: #D32F2F')
    expect(style).toContain('--store-header-bg: #000000')
    expect(style).not.toContain('--store-header-bg: #1b1d20')
    expect(wrapper.attributes('data-themed')).toBe('')
    expect(Object.keys(themeVariables(theme)).length).toBeGreaterThan(10)
  })

  it('colours a Padrão page too', () => {
    const wrapper = mount(StoreFrame, { props: { colour: 'azul', theme } })

    expect(wrapper.attributes('data-presentation')).toBeUndefined()
    expect(wrapper.attributes('style')).toContain('--store-ground: #0B0B0C')
    expect(wrapper.attributes('style')).toContain('color-scheme: dark')
  })

  it('changes nothing without a theme', () => {
    const wrapper = mount(StoreFrame, { props: { colour: 'azul' } })

    expect(wrapper.attributes('data-themed')).toBeUndefined()
    expect(wrapper.attributes('style')).not.toContain('--store-')
  })

  it('refuses a colour that is not #RRGGBB, so no stray string reaches the style', () => {
    const bad = { preset: 'garagem' as const, colours: { ...colours, text: 'red; background: url(x)' } }
    const wrapper = mount(StoreFrame, { props: { colour: 'azul', theme: bad } })

    expect(wrapper.attributes('data-themed')).toBeUndefined()
    expect(wrapper.attributes('style')).not.toContain('url(x)')
  })
})
