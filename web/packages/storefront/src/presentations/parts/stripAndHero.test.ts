import type { StorePage, StorePageStrip, StoreStripItem } from '@encomendo/api'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'

import type { HomeLinks } from '../homeContract'
import { heroAction } from './hero'
import StoreHero from './StoreHero.vue'
import StoreStrip from './StoreStrip.vue'

const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const links: HomeLinks = { kits: '/?secao=kits', build: '/monte', order: '/pedido' }

function strip(...items: StoreStripItem[]): StorePageStrip {
  return { items }
}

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

afterEach(() => {
  document.body.innerHTML = ''
})

describe('StoreStrip', () => {
  it.each([1, 2, 3, 4])('draws %i plain items in a row, each as text', (count) => {
    const items = Array.from({ length: count }, (_, index): StoreStripItem => ({ text: `Promessa ${index + 1}`, kind: 'info' }))
    const wrapper = mount(StoreStrip, { props: { strip: strip(...items) } })

    expect(wrapper.findAll('li')).toHaveLength(count)
    expect(wrapper.text()).toContain(`Promessa ${count}`)
    expect(wrapper.find('a').exists()).toBe(false)
    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.get('ul').attributes('style')).toContain(`--strip-count: ${count}`)
  })

  it('draws nothing for an empty strip', () => {
    expect(mount(StoreStrip, { props: { strip: strip() } }).find('section').exists()).toBe(false)
  })

  it('keeps an info item out of the link look and the tab order, even one that carries a target', () => {
    const wrapper = mount(StoreStrip, { props: { strip: strip({ text: 'Frete a combinar', kind: 'info', target: 'kits' }) } })

    const item = wrapper.get('.strip__item')
    expect(item.element.tagName).toBe('DIV')
    expect(item.classes()).toContain('strip__item--info')
    expect(item.attributes('href')).toBeUndefined()
    expect(item.attributes('tabindex')).toBeUndefined()
  })

  it('draws a link and a button to a section, as real links that emit section on a plain click only', async () => {
    const wrapper = mount(StoreStrip, {
      props: {
        strip: strip({ text: 'Acompanhe', kind: 'link', target: 'tracking' }, { text: 'Kits', kind: 'button', target: 'kits' }),
        sectionHrefs: { kits: '/?secao=kits' },
      },
    })

    const [track, kits] = wrapper.findAll('a')
    expect(track?.attributes('href')).toBe('#acompanhar')
    expect(track?.classes()).toContain('strip__item--link')
    expect(kits?.attributes('href')).toBe('/?secao=kits')
    expect(kits?.classes()).toContain('strip__item--button')
    await track?.trigger('click')
    await track?.trigger('click', { metaKey: true })
    await kits?.trigger('click')
    expect(wrapper.emitted('section')).toEqual([['tracking'], ['kits']])
  })

  it('opens an external address in a new tab with noopener noreferrer nofollow, and says so to screen readers', () => {
    const wrapper = mount(StoreStrip, { props: { strip: strip({ text: 'Instagram', kind: 'link', url: 'https://www.instagram.com/alta' }) } })

    const link = wrapper.get('a')
    expect(link.attributes('href')).toBe('https://www.instagram.com/alta')
    expect(link.attributes('target')).toBe('_blank')
    expect(link.attributes('rel')).toBe('noopener noreferrer nofollow')
    expect(link.text()).toBe('Instagram (abre em nova aba)')
  })

  it.each(['javascript:alert(1)', 'http://alta.com.br', '//evil.example/x', '/relativo', 'https://user:pw@alta.com.br/', 'https://localhost/'])(
    'draws the unsafe address %s as plain text, not a link',
    (url) => {
      const wrapper = mount(StoreStrip, { props: { strip: strip({ text: 'Ir', kind: 'button', url }) } })

      expect(wrapper.find('a').exists()).toBe(false)
      expect(wrapper.text()).toBe('Ir')
    },
  )

  it('shows tenant text as text and draws an icon from the list, never one it does not know', () => {
    const wrapper = mount(StoreStrip, {
      props: {
        strip: strip(
          { text: '<b>forte</b>', kind: 'info', icon: 'video' },
          { text: 'sem ícone', kind: 'info', icon: 'constructor' as StoreStripItem['icon'] },
        ),
      },
    })

    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.text()).toContain('<b>forte</b>')
    const [first, second] = wrapper.findAll('li')
    expect(first?.find('svg[aria-hidden="true"]').exists()).toBe(true)
    expect(second?.find('svg').exists()).toBe(false)
  })

  it('draws no more than four items', () => {
    const items = Array.from({ length: 6 }, (_, index): StoreStripItem => ({ text: `P${index}`, kind: 'info' }))

    expect(mount(StoreStrip, { props: { strip: strip(...items) } }).findAll('li')).toHaveLength(4)
  })
})

describe('heroAction with the owner\'s words', () => {
  it('uses the label when there is one, trimmed, else the target\'s words', () => {
    expect(heroAction(page({ hero: { cta: 'kits', label: '  Ver tudo  ' } }))).toEqual({ target: 'kits', label: 'Ver tudo' })
    expect(heroAction(page({ hero: { cta: 'kits', label: '   ' } }))?.label).toBe('Ver kits prontos')
  })

  it('has default words for each new target, and drops a target that is not on the page', () => {
    const state = { sections: { kits: true, build: true, tracking: true }, footer: { brand: true, social: [] } }

    expect(heroAction(page({ ...state, hero: { cta: 'tracking' } }))?.label).toBe('Acompanhar pedido')
    expect(heroAction(page({ ...state, hero: { cta: 'about' } }))?.label).toBe('Conheça a loja')
    expect(heroAction(page({ ...state, hero: { cta: 'footer' } }))?.label).toBe('Fale com a loja')
    expect(heroAction(page({ sections: { kits: true, build: true, tracking: false }, hero: { cta: 'tracking' } }))).toBeUndefined()
    expect(heroAction(page({ info: { extra: [] }, hero: { cta: 'about' } }))).toBeUndefined()
    expect(heroAction(page({ hero: { cta: 'footer' } }))).toBeUndefined()
  })
})

describe('StoreHero legibility', () => {
  it('keeps the style\'s own scrim without a shade, and draws no overlay', () => {
    const hero = mount(StoreHero, { props: { page: page({ cover: { url: '/api/v1/store/photos/cover' } }), links } })

    expect(hero.find('.hero__shade').exists()).toBe(false)
    expect(hero.classes()).not.toContain('hero--shaded')
    expect(hero.classes()).not.toContain('hero--panel')
    expect(hero.attributes('data-edit-group')).toBe('banner')
  })

  it('lays the owner\'s black over the photo at that percent', () => {
    const hero = mount(StoreHero, { props: { page: page({ cover: { url: '/api/v1/store/photos/cover' }, hero: { shade: 45 } }), links } })

    expect(hero.get('.hero__shade').attributes('style')).toContain('opacity: 0.45')
    expect(hero.classes()).toContain('hero--shaded')
    expect(hero.get('img').attributes('style')).toContain('object-position')
  })

  it('clamps a shade the server should never send, and ignores one on a flat hero', () => {
    const over = mount(StoreHero, { props: { page: page({ cover: { url: '/api/v1/store/photos/cover' }, hero: { shade: 400 } }), links } })
    const flat = mount(StoreHero, { props: { page: page({ hero: { shade: 40 } }), links } })

    expect(over.get('.hero__shade').attributes('style')).toContain('opacity: 0.8')
    expect(flat.find('.hero__shade').exists()).toBe(false)
  })

  it('never turns the style\'s text scrim transparent because of the owner\'s shade', () => {
    // jsdom has no cascade: read the stylesheet. A transparent panel would leave white text on the bare photo.
    const source = readFileSync(join(import.meta.dirname, 'StoreHero.vue'), 'utf8')
    expect(source).not.toMatch(/\.hero--shaded[^{]*\.hero__panel\s*\{[^}]*background:\s*transparent/)
    expect(source).toMatch(/\.hero--photo \.hero__panel\s*\{\s*background:\s*rgb\(27 29 32/)
  })

  it('puts the text on a solid panel when asked', () => {
    const hero = mount(StoreHero, { props: { page: page({ cover: { url: '/api/v1/store/photos/cover' }, hero: { panel: true } }), links } })

    expect(hero.classes()).toContain('hero--panel')
    expect(hero.get('h2').text()).toBe('Alta RPM')
  })

  it('emits section, not navigate, for the sections of the home page', async () => {
    const hero = mount(StoreHero, { props: { page: page({ hero: { cta: 'tracking', label: 'Acompanhar' } }), links } })

    await hero.get('a').trigger('click')
    expect(hero.emitted('section')).toEqual([['tracking']])
    expect(hero.emitted('navigate')).toBeUndefined()
  })
})
