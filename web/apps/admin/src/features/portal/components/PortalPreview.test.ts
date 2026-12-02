import type { StoreCatalog, StorePage } from '@encomendo/api'
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { motoWords } from '../testkit'
import PortalPreview from './PortalPreview.vue'

const catalog: StoreCatalog = {
  categories: [],
  items: [{ id: 'i1', name: 'Guidão baixo', price: { cents: 30000, currency: 'BRL' }, readyDays: 7, fitsValueIds: [], options: [], photos: [] }],
  kits: [],
}

const basePage: StorePage = {
  published: true,
  name: 'Alta RPM',
  words: motoWords,
  colour: 'grafite',
  sections: { kits: true, build: true, tracking: true },
  info: { description: 'Peças para a sua moto', extra: [] },
}

function preview(page: Partial<StorePage>, device: 'phone' | 'desktop' = 'phone') {
  return mount(PortalPreview, { props: { page: { ...basePage, ...page }, catalog, device } })
}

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
})
