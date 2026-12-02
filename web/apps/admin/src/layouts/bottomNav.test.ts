import { BaseDialog } from '@encomendo/ui'
import type { Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { serve as serveStock } from '../features/estoque/testkit'
import { button, closeApps, openApp } from '../testing/app'
import { authSession, problem } from '../testing/fixtures'
import { todayHandler } from '../testing/today'
import { waitFor } from '../testing/waits'

// The bar is the phone's: it is drawn only where the media query matches, so these tests install a matchMedia
// that says "phone", as dashboardLayout.test.ts does. Where the page has no matchMedia (the other test files),
// the layout is the desktop one and the bar is not there.
const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  // @ts-expect-error jsdom has no matchMedia; remove the stub so other tests see none.
  delete window.matchMedia
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

function viewport(phone: boolean): void {
  window.matchMedia = ((query: string) => ({
    matches: phone,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
}

const owner: Permission[] = ['order:read', 'order:write', 'purchase:write', 'receiving:write', 'inventory:adjust', 'catalog:read', 'members:manage']
const viewer: Permission[] = ['order:read', 'catalog:read']

/** open signs in with the permissions, answers the screens the tests only pass through with an error, and opens the app. */
async function open(path: string, permissions: Permission[] = owner, role: 'owner' | 'viewer' = 'owner') {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))),
    todayHandler(),
    ...serveStock().handlers,
    // The screens a test only passes through fail to load, which each of them handles; the bar is what is under test.
    http.get('*/api/v1/admin/*', () => problem(500, 'internal', 'Erro')),
  )
  return openApp(path)
}

const bar = (wrapper: Awaited<ReturnType<typeof open>>['wrapper']) => wrapper.find('nav[aria-label="Navegação principal"]')
const slots = (wrapper: Awaited<ReturnType<typeof open>>['wrapper']) => bar(wrapper).findAll('a, button').map((slot) => slot.text())

describe('the bottom navigation bar', () => {
  it('has Hoje, Pedidos, Compras and Mais on a phone, beside the drawer', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje')

    expect(slots(wrapper)).toEqual(['Hoje', 'Pedidos', 'Compras', 'Mais'])
    expect(wrapper.find('nav[aria-label="Menu principal"]').exists()).toBe(true)
    expect(bar(wrapper).findAll('svg[aria-hidden="true"]')).toHaveLength(4)
    expect(bar(wrapper).findAll('a').map((a) => a.attributes('href'))).toEqual(['/hoje', '/pedidos', '/compras'])
  })

  it('leaves out a slot the role may not open, and always keeps Mais', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje', viewer, 'viewer')

    expect(slots(wrapper)).toEqual(['Hoje', 'Pedidos', 'Mais'])
  })

  it('has only Hoje and Mais for a role without order access', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje', ['catalog:read'], 'viewer')

    expect(slots(wrapper)).toEqual(['Hoje', 'Mais'])
  })

  it('is not drawn at desktop width', async () => {
    viewport(false)
    const { wrapper } = await open('/hoje')

    expect(bar(wrapper).exists()).toBe(false)
    expect(wrapper.find('nav[aria-label="Menu principal"]').exists()).toBe(true)
  })

  it('marks the current slot with aria-current, and an order still counts as Pedidos', async () => {
    viewport(true)
    const { wrapper, router } = await open('/hoje')
    const current = () => bar(wrapper).findAll('[aria-current="page"]').map((slot) => slot.text())
    expect(current()).toEqual(['Hoje'])

    await router.push('/pedidos')
    await flushPromises()
    expect(current()).toEqual(['Pedidos'])

    await router.push('/pedidos/0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d90')
    await flushPromises()
    expect(current()).toEqual(['Pedidos'])

    await router.push('/compras')
    await flushPromises()
    expect(current()).toEqual(['Compras'])
  })

  it('draws Mais as current on a screen only the menu reaches, without aria-current, since it is not a page', async () => {
    viewport(true)
    const { wrapper, router } = await open('/catalogo')
    const mais = () => button(bar(wrapper), 'Mais')

    expect(bar(wrapper).findAll('[aria-current]')).toHaveLength(0)
    expect(mais().classes()).toContain('bottom-nav__slot--current')

    await router.push('/pedidos')
    await flushPromises()
    expect(mais().classes()).not.toContain('bottom-nav__slot--current')
  })

  it('opens the drawer with Mais and gives focus back to it when the drawer closes', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje')
    const mais = () => button(bar(wrapper), 'Mais')
    expect(mais().attributes('aria-expanded')).toBe('false')

    await mais().trigger('click')
    expect(mais().attributes('aria-expanded')).toBe('true')
    expect(document.activeElement).toBe(button(wrapper, 'Fechar menu').element)
    expect(bar(wrapper).attributes('inert')).toBeDefined()

    await button(wrapper, 'Fechar menu').trigger('click')
    await flushPromises()
    expect(mais().attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(mais().element)
    expect(bar(wrapper).attributes('inert')).toBeUndefined()

    await mais().trigger('click')
    await wrapper.get('nav[aria-label="Menu principal"]').trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(document.activeElement).toBe(mais().element)
  })

  it('still returns focus to the top Menu button when that opened the drawer', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje')
    const menu = () => button(wrapper, 'Menu')

    await menu().trigger('click')
    await button(wrapper, 'Fechar menu').trigger('click')
    await flushPromises()

    expect(document.activeElement).toBe(menu().element)
  })

  it('steps aside on a screen with its own bottom bar (Receber itens)', async () => {
    viewport(true)
    const { wrapper, router } = await open('/hoje')
    expect(bar(wrapper).exists()).toBe(true)

    await router.push('/compras/receber')
    await flushPromises()
    expect(bar(wrapper).exists()).toBe(false)

    await router.push('/compras')
    await flushPromises()
    expect(bar(wrapper).exists()).toBe(true)
  })

  it('steps aside on the Receber itens tab of Compras, and only there', async () => {
    viewport(true)
    const { wrapper, router } = await open('/compras')
    await flushPromises()
    expect(bar(wrapper).exists()).toBe(true)

    await router.push('/compras?tab=receber')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(false))

    await router.push('/compras?tab=enviadas')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(true))

    await router.push('/compras?tab=receber')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(false))
    await router.push('/hoje')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(true))
  })

  it('steps aside while Estoque "Contagem" is shown, and comes back on Itens', async () => {
    viewport(true)
    const { wrapper, router } = await open('/estoque')
    await waitFor(() => expect(wrapper.text()).toContain('Camiseta'))
    expect(bar(wrapper).exists()).toBe(true)

    await router.push('/estoque?tab=contagem')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(false))

    await router.push('/estoque')
    await waitFor(() => expect(bar(wrapper).exists()).toBe(true))
  })

  it('steps aside while a sheet is open, and comes back when it closes', async () => {
    viewport(true)
    const { wrapper } = await open('/hoje')
    expect(bar(wrapper).exists()).toBe(true)

    const sheet = mount(BaseDialog, { props: { title: 'Ajustar' }, slots: { default: 'corpo' } })
    await flushPromises()
    expect(bar(wrapper).exists()).toBe(false)

    sheet.unmount()
    await flushPromises()
    expect(bar(wrapper).exists()).toBe(true)
  })
})
