import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { buttonNamed, link, openStore, problem, serveSession, serveStore, settle, signOutEverywhere } from './testing/app'
import { waitFor } from './testing/waits'
import { filter, ids, seatKit, storeCatalog, storePage, storeTracking } from './testing/fixtures'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

describe('the store page', () => {
  it('shows the header, the two big choices, the tracking box and Sobre a loja', async () => {
    serveStore(server)
    const { wrapper } = await openStore('/')

    expect(wrapper.get('h1').text()).toBe('Alta RPM')
    expect(wrapper.text()).toContain('Peças e kits para a sua moto.')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
    expect(wrapper.text()).toContain('Kits prontos')
    expect(wrapper.text()).toContain('Escolha um kit montado pela loja.')
    expect(wrapper.text()).toContain('Escolha peça por peça.')
    expect(wrapper.text()).toContain('Tem o link do pedido? Cole aqui.')
    expect(wrapper.text()).toContain('Retirada')
    expect(wrapper.text()).toContain('Rua das Flores, 10')
  })

  it('sets the brand colour of the page on its root, so only the band and the main button take it', async () => {
    serveStore(server, { page: storePage({ colour: 'vinho' }) })
    const { wrapper } = await openStore('/')

    const root = wrapper.get('.store')
    expect(root.attributes('style')).toContain('--enc-primary: #7A1F34')
  })

  it('opens the one section directly when only Kits prontos is on', async () => {
    serveStore(server, { page: storePage({ sections: { kits: true, build: false, tracking: false } }) })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Kit Banco Touring')
    expect(wrapper.text()).not.toContain('Escolha um kit montado pela loja.')
    expect(wrapper.text()).not.toContain('Tem o link do pedido?')
  })

  it('opens Monte o seu directly when it is the only section on', async () => {
    serveStore(server, { page: storePage({ sections: { kits: false, build: true, tracking: false } }) })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Espelho retrovisor')
    expect(wrapper.text()).toContain('Buscar peça')
  })

  it('says the store is being prepared when it is not published', async () => {
    server.use(http.get('*/api/v1/store/page', () => HttpResponse.json(storePage({ published: false, sections: undefined, info: undefined }))))
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Loja em preparação. Volte em breve.')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })

  it('says the store is not found, with a way to Minhas encomendas', async () => {
    server.use(http.get('*/api/v1/store/page', () => problem(404, 'store_not_found')))
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Loja não encontrada.')
    expect(link(wrapper, 'Ir para Minhas encomendas').exists()).toBe(true)
  })

  it('offers to try again when the page cannot be read', async () => {
    server.use(http.get('*/api/v1/store/page', () => problem(503, 'unavailable')))
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('O servidor não respondeu. Tente de novo em instantes.')
    expect(buttonNamed(wrapper, 'Tentar de novo').exists()).toBe(true)
  })

  it('does not call a catalog for a store the page says is gone while loading', async () => {
    serveStore(server)
    server.use(http.get('*/api/v1/store/catalog', () => problem(404, 'store_not_published')))
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Loja em preparação. Volte em breve.')
  })
})

describe('a page with a style', () => {
  const custom = (overrides: Parameters<typeof storePage>[0] = {}) =>
    storePage({ presentationKey: 'motos_cruiser_1', hero: { title: 'Sua moto do seu jeito', cta: 'kits' }, cover: { url: '/api/v1/store/photos/cover' }, ...overrides })

  it('draws the style in its frame: graphite header without the cover, the hero with it', async () => {
    serveStore(server, { page: custom() })
    const { wrapper } = await openStore('/')

    const frame = wrapper.get('.store')
    expect(frame.attributes('data-presentation')).toBe('motos_cruiser_1')
    expect(frame.attributes('style')).toContain('--store-header-bg')
    expect(wrapper.get('header').classes()).toContain('store-header--graphite')
    expect(wrapper.get('header').find('img').exists()).toBe(false)
    expect(wrapper.get('header').text()).not.toContain('Peças e kits para a sua moto.')
    expect(wrapper.get('.hero img').attributes('src')).toBe('/api/v1/store/photos/cover')
    expect(wrapper.get('.hero').text()).toContain('Peças e kits para a sua moto.')
    expect(link(wrapper, 'Ver kits prontos').attributes('href')).toBe('/?secao=kits')
    expect(wrapper.find('main').classes()).toContain('store__main--styled-home')
  })

  it('reads an unknown key as Padrão', async () => {
    serveStore(server, { page: storePage({ presentationKey: 'motos_retired' }) })
    const { wrapper } = await openStore('/')

    expect(wrapper.get('.store').attributes('data-presentation')).toBeUndefined()
    expect(wrapper.get('header').classes()).toContain('store-header--brand')
    expect(wrapper.text()).toContain('Escolha um kit montado pela loja.')
  })

  it('keeps the styled header with "Loja em preparação" and no hero while unpublished', async () => {
    server.use(http.get('*/api/v1/store/page', () => HttpResponse.json(storePage({ published: false, sections: undefined, info: undefined, presentationKey: 'motos_cruiser_1' }))))
    const { wrapper } = await openStore('/')

    expect(wrapper.get('header').classes()).toContain('store-header--graphite')
    expect(wrapper.text()).toContain('Loja em preparação. Volte em breve.')
    expect(wrapper.find('.hero').exists()).toBe(false)
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })

  it('marks the cart bar to step aside for the order column on the home only', async () => {
    const quote = { lines: [{ price: { cents: 8000, currency: 'BRL' }, items: [{ name: 'Espelho retrovisor', quantity: 1, unitPrice: { cents: 8000, currency: 'BRL' }, options: [], readyNow: false }] }], total: { cents: 8000, currency: 'BRL' }, deposit: { cents: 4000, currency: 'BRL' }, depositPercent: 50, noDepositDue: false, readyBy: '2026-12-12', freightToAgree: false }
    serveStore(server, { page: custom(), quote })
    const { wrapper, router } = await openStore('/')

    await wrapper.get('button[aria-label="Adicionar Espelho retrovisor"]').trigger('click')
    await waitFor(() => expect(wrapper.find('aside.cart-bar').exists()).toBe(true))
    expect(wrapper.get('aside.cart-bar').classes()).toContain('store__bar--aside')
    expect(wrapper.get('aside.order-aside').text()).toContain('Ver pedido')

    await router.push('/monte')
    await settle()
    expect(wrapper.get('aside.cart-bar').classes()).not.toContain('store__bar--aside')
  })

  it('keeps room under the footer while the cart bar shows, and not without a footer', async () => {
    const quote = { lines: [{ price: { cents: 8000, currency: 'BRL' }, items: [{ name: 'Espelho retrovisor', quantity: 1, unitPrice: { cents: 8000, currency: 'BRL' }, options: [], readyNow: false }] }], total: { cents: 8000, currency: 'BRL' }, deposit: { cents: 4000, currency: 'BRL' }, depositPercent: 50, noDepositDue: false, readyBy: '2026-12-12', freightToAgree: false }
    serveStore(server, { page: storePage({ footer: { brand: true, about: 'Oficina de motos.', social: [] } }), quote })
    const { wrapper, router } = await openStore('/monte')
    expect(wrapper.get('.store').classes()).not.toContain('store--bar')

    await wrapper.get('button[aria-label="Adicionar Espelho retrovisor"]').trigger('click')
    await waitFor(() => expect(wrapper.find('aside.cart-bar').exists()).toBe(true))
    expect(wrapper.get('.store').classes()).toContain('store--bar')
    expect(wrapper.find('footer#rodape').exists()).toBe(true)

    await router.push('/pedido')
    await settle()
    expect(wrapper.get('.store').classes()).not.toContain('store--bar')
  })
})

describe('the Serve em step', () => {
  const filtered = () => storePage({ filter })

  it('asks first and shows nothing to buy until the client answers', async () => {
    const seen = serveStore(server, { page: filtered() })
    const { wrapper } = await openStore('/')

    expect(wrapper.text()).toContain('Qual a sua moto?')
    expect(wrapper.text()).toContain('Ver tudo')
    expect(wrapper.text()).not.toContain('Kits prontos')
    expect(seen.catalog).toHaveLength(0)
  })

  it('reads the catalog with the chosen value and shows it as a chip, with the hint', async () => {
    const seen = serveStore(server, { page: filtered() })
    const { wrapper } = await openStore('/')

    await wrapper.findAll('button').find((candidate) => candidate.text() === 'CG 160')?.trigger('click')
    await settle()

    expect(seen.catalog[0]?.url.searchParams.get('fits')).toBe(ids.cg)
    expect(wrapper.text()).toContain('CG 160')
    expect(wrapper.text()).toContain('Mostramos só o que serve para CG 160.')
    expect(wrapper.text()).toContain('Kits prontos')
    expect(buttonNamed(wrapper, 'Remover filtro CG 160').exists()).toBe(true)
  })

  it('keeps the choice while the client moves around, and after a reload of the tab', async () => {
    const seen = serveStore(server, { page: filtered() })
    const first = await openStore('/')
    await first.wrapper.findAll('button').find((candidate) => candidate.text() === 'XRE 300')?.trigger('click')
    await settle()
    first.wrapper.unmount()

    const { wrapper } = await openStore('/')

    expect(seen.catalog.at(-1)?.url.searchParams.get('fits')).toBe(ids.xre)
    expect(wrapper.text()).toContain('Mostramos só o que serve para XRE 300.')
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:fits') ?? 'null')).toEqual({ value: ids.xre })
    expect(localStorage.length).toBe(0)
  })

  it('says there is nothing for a value, and "Ver tudo" reads everything again', async () => {
    serveStore(server, { page: storePage({ filter, sections: { kits: true, build: false, tracking: false } }) })
    server.use(
      http.get('*/api/v1/store/catalog', ({ request }) => {
        const fits = new URL(request.url).searchParams.get('fits')
        return HttpResponse.json(fits === null ? storeCatalog() : { categories: [], items: [], kits: [] })
      }),
    )
    const { wrapper } = await openStore('/')

    await wrapper.findAll('button').find((candidate) => candidate.text() === 'CG 160')?.trigger('click')
    await settle()
    expect(wrapper.text()).toContain('Nada para CG 160 ainda. Veja tudo ou fale com a loja.')
    expect(wrapper.text()).toContain('Nenhum kit para CG 160.')

    await buttonNamed(wrapper, 'Remover filtro CG 160').trigger('click')
    await settle()
    expect(wrapper.text()).toContain('Kit Banco Touring')
  })
})

describe('Kits prontos', () => {
  it('lists the kits of the page, and says when there is none', async () => {
    serveStore(server, { catalog: storeCatalog({ kits: [seatKit(), seatKit({ id: ids.kit2, name: 'Kit Manopla', discount: { cents: 0, currency: 'BRL' } })] }) })
    const { wrapper, router } = await openStore('/?secao=kits')

    expect(wrapper.text()).toContain('Kit Banco Touring')
    expect(wrapper.text()).toContain('Economize')
    expect(wrapper.text()).toContain('Pronto em até 10 dias')
    await buttonNamed(wrapper, 'Ver kit Kit Manopla').trigger('click')
    await settle()
    expect(router.currentRoute.value.path).toBe(`/kits/${ids.kit2}`)
  })

  it('says "Nenhum kit no momento."', async () => {
    serveStore(server, { catalog: storeCatalog({ kits: [] }) })
    const { wrapper } = await openStore('/?secao=kits')

    expect(wrapper.text()).toContain('Nenhum kit no momento.')
  })
})

describe('the other hosts', () => {
  it('shows not found for a host that is no store', async () => {
    const { wrapper } = await openStore('/', { kind: 'unknown' })

    expect(wrapper.get('h1').text()).toBe('Loja não encontrada.')
    expect(link(wrapper, 'Ir para Minhas encomendas').attributes('href')).toBe('/minhas-encomendas')
  })

  it('opens only Minhas encomendas and Entrar on the conta host', async () => {
    serveSession(server)
    server.use(http.get('*/api/v1/me/orders', () => HttpResponse.json({ items: [] })))
    const { wrapper, router } = await openStore('/', { kind: 'account' })
    await settle()
    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
    expect(wrapper.get('h2').text()).toBe('Minhas encomendas')

    await router.push('/monte')
    expect(router.currentRoute.value.path).toBe('/minhas-encomendas')
    await router.push('/entrar')
    expect(router.currentRoute.value.path).toBe('/entrar')
  })

  it('opens the tracking page even while the page is not published', async () => {
    server.use(
      http.get('*/api/v1/store/page', () => HttpResponse.json(storePage({ published: false }))),
      http.get('*/api/v1/store/track/tok_abc123', () => HttpResponse.json(storeTracking())),
    )
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    expect(router.currentRoute.value.name).toBe('acompanhar')
    expect(wrapper.text()).toContain('Pedido P-0231')
    expect(wrapper.text()).not.toContain('Loja em preparação')
  })

  it('opens the menu with its three entries', async () => {
    serveStore(server)
    const { wrapper } = await openStore('/')

    await buttonNamed(wrapper, 'Menu').trigger('click')
    const menu = wrapper.get('nav[aria-label="Menu da loja"]')
    expect(menu.text()).toContain('Acompanhar pedido')
    expect(menu.text()).toContain('Minhas encomendas')
    expect(menu.text()).toContain('Sobre a loja')
  })
})
