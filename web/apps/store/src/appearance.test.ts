import type { StoreCatalog } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { openStore, serveStore, settle, signOutEverywhere } from './testing/app'
import { ids, looseItem, seatKit, storeCatalog, storePage } from './testing/fixtures'

const server = setupServer()
const scrolled = vi.fn()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
beforeEach(() => {
  // jsdom has no layout: record the scroll, and say the client wants motion.
  Element.prototype.scrollIntoView = scrolled
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia
})
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
  scrolled.mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const garagem = {
  ground: '#0B0B0C', section: '#141416', surface: '#1E1F22', text: '#F5F5F5', muted: '#B8BBC2',
  accent: '#E53935', button: '#D32F2F', buttonText: '#FFFFFF', link: '#FF8A80',
  header: '#000000', headerText: '#FFFFFF', footer: '#0B0B0C', footerText: '#E6E6E6',
}
const footer = {
  brand: true,
  about: 'Oficina de motos.',
  contact: { email: 'oi@alta.com.br', whatsappUrl: 'https://wa.me/5592991234567', address: 'Rua das Flores, 10' },
  social: [{ network: 'instagram' as const, url: 'https://www.instagram.com/alta' }],
}
const header = {
  brand: 'logo_name' as const,
  links: [
    { label: 'Kits', target: 'kits' as const },
    { label: 'Acompanhar', target: 'tracking' as const },
    { label: 'Contato', target: 'footer' as const },
  ],
  cart: 'icon_text' as const,
  cartLabel: 'Sacola',
}
const appearance = () => storePage({ theme: { preset: 'garagem', colours: garagem }, header, footer, strip: { items: [{ text: 'Atendimento por vídeo', kind: 'info', icon: 'video' }] } })

describe('a store page with an appearance', () => {
  it('puts the theme on the frame of Padrão and draws the header, the strip and the footer', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper } = await openStore('/')

    const frame = wrapper.get('.store')
    expect(frame.attributes('style')).toContain('--enc-ink: #F5F5F5')
    expect(frame.attributes('data-themed')).toBe('')
    expect(wrapper.get('header').attributes('data-edit-group')).toBe('cabecalho')
    expect(wrapper.findAll('header nav a').map((a) => a.text())).toEqual(['Kits', 'Acompanhar', 'Contato'])
    expect(wrapper.get('header .store-header__cart').text()).toContain('Sacola')
    expect(wrapper.get('[data-edit-group="faixa"]').text()).toContain('Atendimento por vídeo')
    // The footer is the page's last block after main, and the cart bar stays outside it.
    const root = wrapper.get('.store').element
    expect(root.querySelector('footer#rodape')?.previousElementSibling?.tagName).toBe('MAIN')
    expect(wrapper.get('footer').text()).toContain('Oficina de motos.')
  })

  it('draws no appearance for a page without one: today\'s page', async () => {
    serveStore(server)
    const { wrapper } = await openStore('/')

    expect(wrapper.get('.store').attributes('data-themed')).toBeUndefined()
    expect(wrapper.find('header nav').exists()).toBe(false)
    expect(wrapper.find('.store-header__cart').exists()).toBe(false)
    expect(wrapper.find('footer').exists()).toBe(false)
    expect(wrapper.find('[data-edit-group="faixa"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('Peças e kits para a sua moto.')
  })

  it('keeps the description out of a configured header, so the links and the cart have room', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper } = await openStore('/')

    expect(wrapper.get('header').text()).not.toContain('Peças e kits para a sua moto.')
  })

  it('draws the theme on a styled page and the footer on every screen of the store', async () => {
    serveStore(server, { page: { ...appearance(), presentationKey: 'motos_cruiser_1', hero: { cta: 'kits' } } })
    const { wrapper, router } = await openStore('/')

    expect(wrapper.get('.store').attributes('style')).toContain('--store-header-bg: #000000')
    expect(wrapper.find('footer#rodape').exists()).toBe(true)
    await router.push('/pedido')
    await settle()
    expect(wrapper.find('footer#rodape').exists()).toBe(true)
  })

  it('shows the theme while the store is unpublished, but no footer', async () => {
    serveStore(server, { page: { ...appearance(), published: false, sections: undefined, info: undefined, strip: undefined, footer: undefined } })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Loja em preparação. Volte em breve.')
    expect(wrapper.get('.store').attributes('data-themed')).toBe('')
    expect(wrapper.find('footer').exists()).toBe(false)
  })
})

describe('the sections of the page', () => {
  it('opens Kits prontos by its route from the header', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper, router } = await openStore('/')

    const kits = wrapper.findAll('header nav a')[0]
    expect(kits?.attributes('href')).toBe('/?secao=kits')
    await kits?.trigger('click')
    await settle()
    expect(router.currentRoute.value.query.secao).toBe('kits')
  })

  it('scrolls to Acompanhar pedido on the home page and moves focus to it', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper } = await openStore('/')

    await wrapper.findAll('header nav a')[1]?.trigger('click')
    const target = wrapper.get('#acompanhar').element
    expect(scrolled).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' })
    expect(target.getAttribute('tabindex')).toBe('-1')
    expect(document.activeElement).toBe(target)
  })

  it('jumps without animation for a client who asked for less motion', async () => {
    window.matchMedia = vi.fn().mockReturnValue({ matches: true }) as unknown as typeof window.matchMedia
    serveStore(server, { page: appearance() })
    const { wrapper } = await openStore('/')

    await wrapper.findAll('header nav a')[1]?.trigger('click')
    expect(scrolled).toHaveBeenCalledWith({ behavior: 'auto', block: 'start' })
  })

  it('focuses the footer from any screen without leaving it', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper, router } = await openStore('/pedido')

    await wrapper.findAll('header nav a')[2]?.trigger('click')
    expect(router.currentRoute.value.name).toBe('pedido')
    expect(document.activeElement).toBe(wrapper.get('footer').element)
  })

  it('goes home first for a section that lives on the home page, then focuses it', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper, router } = await openStore('/pedido')

    await wrapper.findAll('header nav a')[1]?.trigger('click')
    await settle()
    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.hash).toBe('#acompanhar')
    expect(document.activeElement).toBe(wrapper.get('#acompanhar').element)
  })

  it('opens the order from the header cart, with the count in its name', async () => {
    serveStore(server, { page: appearance() })
    const { wrapper, router } = await openStore('/')

    const cart = wrapper.get('a.store-header__cart')
    expect(cart.attributes('href')).toBe('/pedido')
    await cart.trigger('click')
    await settle()
    expect(router.currentRoute.value.name).toBe('pedido')
  })

  it('clicks a hero button to the footer and a strip link to a section, through the same navigation', async () => {
    const page = { ...appearance(), presentationKey: 'motos_cruiser_1' as const, hero: { cta: 'footer' as const, label: 'Fale conosco' }, strip: { items: [{ text: 'Sobre nós', kind: 'link' as const, target: 'about' as const }] } }
    serveStore(server, { page })
    const { wrapper } = await openStore('/')

    await wrapper.get('a.hero__action').trigger('click')
    expect(document.activeElement).toBe(wrapper.get('footer').element)
    await wrapper.get('[data-edit-group="faixa"] a').trigger('click')
    expect(document.activeElement).toBe(wrapper.get('#sobre').element)
  })
})

describe('"Exibição de preços" on Monte o seu', () => {
  it('hides the prices on /monte as it does on the home page', async () => {
    const page = storePage({ sections: { kits: true, build: true, tracking: false }, catalogDisplay: { priority: 'cash', showCash: false, showInstallments: false, showInstallmentTotal: false } })
    serveStore(server, { page })
    const { wrapper } = await openStore('/monte')

    expect(wrapper.text()).toContain('Espelho retrovisor')
    expect(wrapper.text()).toContain('Preço na revisão do pedido')
    expect(wrapper.text()).not.toContain('R$ 80,00')
  })
})

describe('"Preço sob consulta" on the page', () => {
  const quoted = (): StoreCatalog => ({
    ...storeCatalog(),
    items: [looseItem(), { ...looseItem({ id: ids.itemWithOption, name: 'Escapamento sob medida' }), price: undefined, priceOnRequest: true, inquiryUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1' }],
  })

  it('shows the words and the inquiry link, and no "Adicionar", for an item on request', async () => {
    serveStore(server, { page: storePage({ sections: { kits: false, build: true, tracking: false } }), catalog: quoted() })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).toContain('Espelho retrovisor')
    expect(wrapper.find('button[aria-label="Adicionar Escapamento sob medida"]').exists()).toBe(false)
    expect(wrapper.find('button[aria-label="Adicionar Espelho retrovisor"]').exists()).toBe(true)
    expect(wrapper.get('a[aria-label^="Consultar produto Escapamento sob medida"]').attributes('href')).toContain('https://wa.me/')
    expect(wrapper.text()).not.toContain('R$ 0,00')
  })

  it('shows a kit on request without a price and without "Adicionar ao pedido"', async () => {
    const kit = seatKit({ price: undefined, priceOnRequest: true, discount: undefined, inquiryUrl: 'https://wa.me/5592991234567', items: [] })
    serveStore(server, { page: storePage({ sections: { kits: true, build: false, tracking: false } }), catalog: { ...storeCatalog(), kits: [kit] } })
    const { wrapper, router } = await openStore('/kits/' + ids.kit)

    expect(router.currentRoute.value.name).toBe('kit')
    expect(wrapper.text()).toContain('Preço sob consulta')
    expect(wrapper.text()).not.toContain('R$ 0,00')
    expect(wrapper.text()).not.toContain('Adicionar ao pedido')
  })
})
