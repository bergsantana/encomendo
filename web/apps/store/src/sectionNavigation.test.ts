import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { createMemoryHistory, createRouter, RouterView, type RouteLocationNormalized } from 'vue-router'

import { storeScrollBehavior } from './router'
import { focusAnchor, focusMainHeading, useSectionNavigation } from './sectionNavigation'

const scrolled = vi.fn()

beforeEach(() => {
  // jsdom has no layout: record the scroll, and say the client wants motion.
  Element.prototype.scrollIntoView = scrolled
  window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as unknown as typeof window.matchMedia
})
afterEach(() => {
  scrolled.mockClear()
  document.body.innerHTML = ''
})
enableAutoUnmount(afterEach)

type Navigation = ReturnType<typeof useSectionNavigation>

/** harness mounts a router with the store's section routes and hands back the composable. */
async function harness(start: string, screens: { home?: string; monte?: string } = {}) {
  const home = { render: () => h('div', { innerHTML: screens.home ?? '' }) }
  const monte = { render: () => h('div', { innerHTML: screens.monte ?? '<h2>Monte o seu</h2>' }) }
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: home },
      { path: '/monte', name: 'monte', component: monte },
      { path: '/pedido', name: 'pedido', component: home },
    ],
  })
  let navigation: Navigation | undefined
  const root = {
    setup() {
      navigation = useSectionNavigation()
      return () => h('div', [h('header', [h('a', { href: '#', id: 'link' }, 'Link')]), h('main', [h(RouterView)])])
    },
  }
  await router.push(start)
  const wrapper = mount(root, { global: { plugins: [router] }, attachTo: document.body })
  await flushPromises()
  if (navigation === undefined) throw new Error('the composable did not run')
  return { wrapper, router, navigation }
}

describe('go', () => {
  it('opens Kits prontos as a query and focuses its block when the home has it', async () => {
    const { router, navigation } = await harness('/', { home: '<section id="kits">Kits</section>' })

    await navigation.go('kits')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.query.secao).toBe('kits')
    const kits = document.getElementById('kits')
    expect(scrolled).toHaveBeenCalledWith({ behavior: 'smooth', block: 'start' })
    expect(document.activeElement).toBe(kits)
    expect(kits?.getAttribute('tabindex')).toBe('-1')
  })

  it('falls back to the fit question while the kits are not there yet', async () => {
    const { navigation } = await harness('/', { home: '<div id="sua-escolha">Qual a sua moto?</div>' })

    await navigation.go('kits')
    await flushPromises()

    expect(document.activeElement).toBe(document.getElementById('sua-escolha'))
  })

  it('does not throw when neither the kits nor the question are drawn', async () => {
    const { router, navigation } = await harness('/')

    await expect(navigation.go('kits')).resolves.toBeUndefined()
    expect(router.currentRoute.value.query.secao).toBe('kits')
    expect(scrolled).not.toHaveBeenCalled()
  })

  it('scrolls an anchor of the home from the home, without moving the route', async () => {
    const { router, navigation } = await harness('/', { home: '<section id="acompanhar">Acompanhar</section>' })

    await navigation.go('tracking')

    expect(router.currentRoute.value.hash).toBe('')
    expect(document.activeElement).toBe(document.getElementById('acompanhar'))
  })

  it('goes home with the hash first when the anchor lives on the home page', async () => {
    const { router, navigation } = await harness('/pedido', { home: '<section id="sobre">Sobre</section>' })

    await navigation.go('about')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('home')
    expect(router.currentRoute.value.hash).toBe('#sobre')
    expect(document.activeElement).toBe(document.getElementById('sobre'))
  })

  it('moves focus to the heading of Monte o seu, so a keyboard client lands at its start', async () => {
    const { router, navigation } = await harness('/')
    document.getElementById('link')?.focus()

    await navigation.go('build')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('monte')
    const heading = document.querySelector('main h2')
    expect(document.activeElement).toBe(heading)
    expect(heading?.getAttribute('tabindex')).toBe('-1')
  })
})

describe('focusMainHeading', () => {
  it('waits for a heading that is not drawn yet, then focuses it', async () => {
    const main = document.createElement('main')
    main.innerHTML = '<p role="status">Carregando a loja…</p>'
    document.body.append(main)

    focusMainHeading()
    expect(document.activeElement).toBe(document.body)
    main.insertAdjacentHTML('beforeend', '<h2>Monte o seu</h2>')
    await flushPromises()

    expect(document.activeElement).toBe(main.querySelector('h2'))
  })

  it('leaves the focus alone when the client already moved into the screen', async () => {
    const main = document.createElement('main')
    main.innerHTML = '<button id="mine">Buscar</button>'
    document.body.append(main)
    focusMainHeading()
    document.getElementById('mine')?.focus()

    main.insertAdjacentHTML('beforeend', '<h2>Monte o seu</h2>')
    await flushPromises()

    expect(document.activeElement).toBe(document.getElementById('mine'))
  })

  it('stops watching when told to', async () => {
    const main = document.createElement('main')
    document.body.append(main)
    const stop = focusMainHeading()
    stop()

    main.insertAdjacentHTML('beforeend', '<h1>Tarde</h1>')
    await flushPromises()

    expect(document.activeElement).toBe(document.body)
  })

  it('does nothing on a page without main', () => {
    expect(() => focusMainHeading()()).not.toThrow()
  })
})

describe('focusAnchor', () => {
  it('returns false for an id the page does not have', () => {
    expect(focusAnchor('nao-existe')).toBe(false)
  })
})

describe('storeScrollBehavior', () => {
  const at = (name: string, path: string, hash = ''): RouteLocationNormalized => ({ name, path, hash }) as RouteLocationNormalized
  const home = at('home', '/')

  it('keeps the position for a change that only touches the query of the home, so go() has the last scroll', () => {
    expect(storeScrollBehavior({ ...home, hash: '' }, home, null)).toBe(false)
  })

  it('starts at the top for another screen, and returns to the saved position on back', () => {
    expect(storeScrollBehavior(at('monte', '/monte'), home, null)).toEqual({ top: 0 })
    expect(storeScrollBehavior(home, at('monte', '/monte'), { left: 0, top: 480 })).toEqual({ left: 0, top: 480 })
  })

  it('scrolls to a hash, jumping for a client who asked for less motion', () => {
    expect(storeScrollBehavior(at('home', '/', '#rodape'), at('pedido', '/pedido'), null)).toEqual({ el: '#rodape', behavior: 'smooth' })
    window.matchMedia = vi.fn().mockReturnValue({ matches: true }) as unknown as typeof window.matchMedia
    expect(storeScrollBehavior(at('home', '/', '#rodape'), home, null)).toEqual({ el: '#rodape', behavior: 'auto' })
  })
})
