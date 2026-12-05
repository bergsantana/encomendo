import type { StoreCatalog, StorePage } from '@encomendo/api'
import { themePresets } from '@encomendo/storefront'
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { motoWords } from '../testkit'
import PortalPreview from './PortalPreview.vue'

const catalog: StoreCatalog = {
  categories: [],
  items: [{ id: 'i1', name: 'Guidão baixo', price: { cents: 30000, currency: 'BRL' }, readyDays: 7, fitsValueIds: [], options: [], photos: [], priceOnRequest: false }],
  kits: [],
}

const basePage: StorePage = {
  published: true,
  name: 'Alta RPM',
  words: motoWords,
  colour: 'grafite',
  takesOrders: false,
  sections: { kits: true, build: true, tracking: true },
  info: { description: 'Peças para a sua moto', extra: [] },
}

function preview(page: Partial<StorePage>, device: 'phone' | 'desktop' = 'phone') {
  return mount(PortalPreview, { props: { page: { ...basePage, ...page }, catalog, device } })
}

const garagem = themePresets.find((entry) => entry.key === 'garagem')?.colours
const dark: Partial<StorePage> = garagem === undefined ? {} : { theme: { preset: 'garagem', colours: garagem } }

afterEach(() => vi.unstubAllGlobals())

describe('PortalPreview', () => {
  it('draws the composition of a style that has code behind it, with the style\'s graphite header', () => {
    const wrapper = preview({ presentationKey: 'motos_cruiser_1', hero: {} })

    expect(wrapper.get('[data-presentation]').attributes('data-presentation')).toBe('motos_cruiser_1')
    expect(wrapper.get('header').classes()).toContain('store-header--graphite')
    expect(wrapper.text()).toContain('Guidão baixo')
    expect(wrapper.text()).toContain('Seu pedido está vazio')
  })

  it.each([[undefined], [''], ['no_such_style'], ['constructor']])('draws Padrão for the key %j, with the owner\'s header and the description in it', (key) => {
    const wrapper = preview({ presentationKey: key })

    expect(wrapper.find('[data-presentation]').exists()).toBe(false)
    expect(wrapper.get('header').classes()).toContain('store-header--brand')
    expect(wrapper.get('header').text()).toContain('Peças para a sua moto')
    expect(wrapper.text()).toContain('Monte o seu')
  })

  it('is a picture named as an image, with its content inert', () => {
    const wrapper = preview({ presentationKey: 'motos_cruiser_1', hero: {} })
    const frame = wrapper.get('[role=img]')

    expect(frame.attributes('aria-label')).toBe('Prévia da página da loja')
    expect(frame.get('.stage').attributes('inert')).toBeDefined()
    expect(wrapper.emitted()).toEqual({})
  })

  it('is as wide as a phone on the phone, with no logical width of its own', () => {
    const wrapper = preview({})

    expect(wrapper.get('.frame').classes()).toContain('frame--phone')
    expect(wrapper.get('.stage').attributes('style') ?? '').not.toContain('width')
  })

  it('lays the desktop out at 1280 px and scales it to the width of the frame', async () => {
    let notify: ResizeObserverCallback = () => undefined
    const disconnect = vi.fn()
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(callback: ResizeObserverCallback) {
          notify = callback
        }
        observe = vi.fn()
        disconnect = disconnect
      },
    )
    const wrapper = preview({}, 'desktop')
    const stage = wrapper.get('.stage')
    expect(stage.attributes('style')).toContain('width: 1280px')
    expect(stage.attributes('style')).toContain('--preview-zoom: 1')

    notify([{ contentRect: { width: 640 } } as ResizeObserverEntry], {} as ResizeObserver)
    await wrapper.vm.$nextTick()
    expect(stage.attributes('style')).toContain('--preview-zoom: 0.5')

    notify([{ contentRect: { width: 2000 } } as ResizeObserverEntry], {} as ResizeObserver)
    await wrapper.vm.$nextTick()
    expect(stage.attributes('style')).toContain('--preview-zoom: 1')

    wrapper.unmount()
    expect(disconnect).toHaveBeenCalled()
  })

  it('works without a ResizeObserver', () => {
    const wrapper = preview({}, 'desktop')

    expect(wrapper.get('.stage').attributes('style')).toContain('--preview-zoom: 1')
  })

  it('paints the colours of the page on the frame, and nothing without them', () => {
    expect(preview({}).get('.screen').attributes('style')).not.toContain('--store-header-bg')
    expect(preview(dark).get('.screen').attributes('style')).toContain('--store-header-bg: #000000')
  })

  it('draws the header the page has, with its links and cart, on Padrão too', () => {
    const wrapper = preview({ header: { brand: 'name', links: [{ label: 'Nossos kits', target: 'kits' }], cart: 'icon', cartLabel: 'Sacola' } })

    expect(wrapper.get('header').text()).toContain('Nossos kits')
    expect(wrapper.get('header').text()).toContain('Sacola')
  })

  it('leaves the description out of the header once the owner set the header up, as the store page does', () => {
    const wrapper = preview({ header: { brand: 'logo_name', links: [{ label: 'Nossos kits', target: 'kits' }], cart: 'icon', cartLabel: 'Carrinho' } })

    expect(wrapper.get('header').text()).not.toContain('Peças para a sua moto')
    expect(wrapper.get('header').text()).toContain('Nossos kits')
  })

  it('draws the footer only when the page has one, after the page', () => {
    expect(preview({}).find('footer').exists()).toBe(false)

    const wrapper = preview({ footer: { brand: true, about: 'Oficina de motos', social: [] } })
    expect(wrapper.get('footer').text()).toContain('Oficina de motos')
    expect(wrapper.get('footer').attributes('data-edit-group')).toBe('rodape')
  })

  it('draws the strip the page has', () => {
    const wrapper = preview({ presentationKey: 'motos_cruiser_1', hero: {}, strip: { items: [{ text: 'Frete para todo o Brasil', kind: 'info' }] } })

    expect(wrapper.text()).toContain('Frete para todo o Brasil')
    expect(wrapper.find('[data-edit-group=faixa]').exists()).toBe(true)
  })
})

describe('PortalPreview: click to edit', () => {
  const box = (top: number, bottom: number, left = 0, right = 400) => ({ top, bottom, left, right, width: right - left, height: bottom - top, x: left, y: top, toJSON: () => ({}) }) as DOMRect

  /** laidOut gives each editable part a box, as the layout would: the header on top of the catalog area, the footer under it, the catalog one big area. */
  function laidOut() {
    const wrapper = preview({ presentationKey: 'motos_cruiser_1', hero: {}, strip: { items: [{ text: 'Frete', kind: 'info' }] }, footer: { brand: true, about: 'Oficina', social: [] } })
    const boxes: Record<string, DOMRect> = { cabecalho: box(0, 60), faixa: box(60, 100), catalogo: box(100, 700), rodape: box(700, 800), banner: box(60, 300) }
    for (const part of wrapper.findAll('[data-edit-group]')) {
      const found = boxes[part.attributes('data-edit-group') ?? '']
      if (found !== undefined) vi.spyOn(part.element, 'getBoundingClientRect').mockReturnValue(found)
    }
    return wrapper
  }

  it('says "Clique em uma parte da prévia para editá-la." in the line before the picture', () => {
    const wrapper = laidOut()

    const hint = wrapper.get('.hint')
    expect(hint.text()).toContain('Clique em uma parte da prévia para editá-la.')
    expect(hint.element.compareDocumentPosition(wrapper.get('.frame').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it.each([
    ['the header', 30, 'cabecalho'],
    ['the strip', 80, 'faixa'],
    ['the catalog', 400, 'catalogo'],
    ['the footer', 750, 'rodape'],
  ])('opens the group of %s', async (_name, y, group) => {
    const wrapper = laidOut()

    await wrapper.get('.frame').trigger('click', { clientX: 50, clientY: y })

    expect(wrapper.emitted('edit')).toEqual([[group]])
  })

  it('opens the innermost part when one holds another: the smallest box wins', async () => {
    const wrapper = laidOut()
    vi.spyOn(wrapper.get('[data-edit-group=catalogo]').element, 'getBoundingClientRect').mockReturnValue(box(0, 800))

    await wrapper.get('.frame').trigger('click', { clientX: 50, clientY: 30 })
    await wrapper.get('.frame').trigger('click', { clientX: 50, clientY: 400 })

    expect(wrapper.emitted('edit')).toEqual([['cabecalho'], ['catalogo']])
  })

  it('does nothing for a click that is not on a part, or beside one', async () => {
    const wrapper = laidOut()

    await wrapper.get('.frame').trigger('click', { clientX: 50, clientY: 900 })
    await wrapper.get('.frame').trigger('click', { clientX: 500, clientY: 30 })

    expect(wrapper.emitted('edit')).toBeUndefined()
  })

  it('outlines the part under the pointer and names it in words, then lets go', async () => {
    const wrapper = laidOut()
    const header = wrapper.get('[data-edit-group=cabecalho]')

    await wrapper.get('.frame').trigger('mousemove', { clientX: 50, clientY: 30 })
    expect(header.attributes('data-edit-hover')).toBeDefined()
    expect(wrapper.text()).toContain('Editar: Cabeçalho')

    await wrapper.get('.frame').trigger('mousemove', { clientX: 50, clientY: 750 })
    expect(header.attributes('data-edit-hover')).toBeUndefined()
    expect(wrapper.text()).toContain('Editar: Rodapé')

    await wrapper.get('.frame').trigger('mouseleave')
    expect(wrapper.text()).not.toContain('Editar:')
    expect(wrapper.find('[data-edit-hover]').exists()).toBe(false)
  })

  it('is not a control: nothing in the picture takes the keyboard', () => {
    const wrapper = laidOut()

    expect(wrapper.get('.frame').attributes('tabindex')).toBeUndefined()
    expect(wrapper.get('.stage').attributes('inert')).toBeDefined()
  })
})
