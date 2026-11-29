import type { Permission, ProductionToday, StockItem } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { settingsUsing, encomendaMontagem } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { camisetaG, caneca, serve as serveStock } from '../estoque/testkit'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const plain = (text: string) => text.replace(/\s+/g, ' ').trim()

interface Backend {
  role?: 'owner' | 'admin' | 'staff' | 'viewer'
  permissions?: Permission[]
  stockEnabled?: boolean
  productionEnabled?: boolean
  production?: ProductionToday
  low?: StockItem[]
}

const calls = { production: 0, inventory: 0 }

/** openHoje opens Hoje in a store with the given parts turned on, as the given role. */
async function openHoje(backend: Backend = {}, ...extra: Parameters<typeof server.use>) {
  calls.production = 0
  calls.inventory = 0
  const role = backend.role ?? 'admin'
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: backend.permissions ?? ['order:read', 'inventory:adjust'] }))),
    todayHandler(),
    ...extra,
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { stockEnabled: backend.stockEnabled ?? false, productionEnabled: backend.productionEnabled ?? false }))),
    http.get('*/api/v1/admin/production/today', () => {
      calls.production += 1
      return HttpResponse.json(backend.production ?? { enabled: true, startedThisWeek: 12, capacity: 40 })
    }),
    http.get('*/api/v1/admin/inventory/today', () => {
      calls.inventory += 1
      return HttpResponse.json({ low: backend.low ?? [camisetaG] })
    }),
  )
  const app = await openApp('/hoje')
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando'))
  await flushPromises()
  return app
}

describe('"Produção desta semana"', () => {
  it('is a card that opens Produção, with the units started against the capacity', async () => {
    const { wrapper } = await openHoje({ productionEnabled: true })

    await waitFor(() => expect(wrapper.findAll('a.card').map((card) => plain(card.text()))).toContain('Produção desta semana 12 de 40 unidades'))
    const card = wrapper.findAll('a.card').find((each) => each.text().includes('Produção desta semana'))
    expect(card?.attributes('href')).toBe('/producao')
  })

  it('says only the units when the store has no weekly limit', async () => {
    const { wrapper } = await openHoje({ productionEnabled: true, production: { enabled: true, startedThisWeek: 7, capacity: null } })

    await waitFor(() => expect(wrapper.findAll('a.card').map((card) => plain(card.text()))).toContain('Produção desta semana 7 unidades'))
  })

  it('shows for every role that sees Produção, a Visualizador too', async () => {
    const { wrapper } = await openHoje({ productionEnabled: true, role: 'viewer', permissions: ['order:read'] })

    await waitFor(() => expect(wrapper.text()).toContain('Produção desta semana'))
  })

  it('is not there, and is never asked for, while the store does not use Produção', async () => {
    const { wrapper } = await openHoje({ productionEnabled: false })

    expect(wrapper.text()).not.toContain('Produção desta semana')
    expect(calls.production).toBe(0)
  })

  it('is left out when the API says Produção is off, or cannot be read', async () => {
    const off = await openHoje({ productionEnabled: true, production: { enabled: false } })
    await waitFor(() => expect(calls.production).toBeGreaterThan(0))
    await flushPromises()
    expect(off.wrapper.text()).not.toContain('Produção desta semana')
    off.wrapper.unmount()

    const broken = await openHoje({ productionEnabled: true }, http.get('*/api/v1/admin/production/today', () => new HttpResponse(null, { status: 500 })))
    await waitFor(() => expect(broken.wrapper.findAll('a.card').length).toBeGreaterThanOrEqual(4))
    expect(broken.wrapper.text()).not.toContain('Produção desta semana')
    expect(broken.wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('"Estoque baixo" in "Precisa de você"', () => {
  const needs = (wrapper: Awaited<ReturnType<typeof openHoje>>['wrapper']) => wrapper.findAll('#needs-you ~ ul li').map((li) => plain(li.text()))

  it('names the item with what is available and its minimum, for the Dono and Admin with Estoque on', async () => {
    const { wrapper } = await openHoje({ stockEnabled: true })

    await waitFor(() => expect(needs(wrapper)).toEqual(['Estoque baixo: Camiseta · Tamanho: G (2 de 4). Repor estoque']))
    expect(wrapper.text()).not.toContain('Nada precisa de você agora.')
  })

  it('opens Estoque on "Estoque baixo", and "Repor estoque" opens that item\'s restock', async () => {
    const { wrapper } = await openHoje({ stockEnabled: true })
    await waitFor(() => expect(wrapper.findAll('#needs-you ~ ul a')).toHaveLength(2))

    const [entry, restock] = wrapper.findAll('#needs-you ~ ul a')
    expect(entry?.attributes('href')).toBe('/estoque?filter=low')
    expect(restock?.attributes('href')).toBe(`/estoque?filter=low&repor=${camisetaG.id}`)
    expect(restock?.attributes('aria-label')).toBe('Repor estoque: Camiseta · Tamanho: G')
  })

  it('lists every item below its minimum', async () => {
    const { wrapper } = await openHoje({ stockEnabled: true, low: [camisetaG, { ...caneca, minQuantity: 30, available: 20, low: true }] })

    await waitFor(() => expect(needs(wrapper)).toHaveLength(2))
    expect(needs(wrapper)[1]).toContain('Estoque baixo: Caneca branca (20 de 30).')
  })

  it('is not asked for while Estoque is off, nor by a role that does not change the stock', async () => {
    const off = await openHoje({ stockEnabled: false })
    expect(calls.inventory).toBe(0)
    expect(off.wrapper.text()).not.toContain('Estoque baixo')
    off.wrapper.unmount()

    const staff = await openHoje({ stockEnabled: true, role: 'staff', permissions: ['order:read', 'production:write'] })
    await flushPromises()
    expect(calls.inventory).toBe(0)
    expect(staff.wrapper.text()).not.toContain('Estoque baixo')
  })

  it('says nothing needs the team when no item is low, and still opens when Estoque cannot be read', async () => {
    const none = await openHoje({ stockEnabled: true, low: [] })
    await waitFor(() => expect(calls.inventory).toBeGreaterThan(0))
    await flushPromises()
    expect(none.wrapper.text()).toContain('Nada precisa de você agora.')
    none.wrapper.unmount()

    const broken = await openHoje({ stockEnabled: true }, http.get('*/api/v1/admin/inventory/today', () => new HttpResponse(null, { status: 500 })))
    await flushPromises()
    expect(broken.wrapper.text()).toContain('Nada precisa de você agora.')
    expect(broken.wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('Estoque opened from Hoje', () => {
  it('opens on "Estoque baixo" and, with "Repor estoque", on that item\'s restock sheet', async () => {
    server.use(...serveStock({ stockEnabled: true, mainSupplier: true }).handlers)
    const { wrapper } = await (async () => {
      server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions: ['order:read', 'inventory:adjust', 'catalog:read'] }))), todayHandler())
      return openApp(`/estoque?filter=low&repor=${camisetaG.id}`)
    })()

    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    expect(wrapper.get('[role=dialog] h2').text()).toBe('Repor estoque')
    // Only the low item is listed behind the sheet.
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect((wrapper.get('input[type=radio][value=low]').element as HTMLInputElement).checked).toBe(true)
  })
})
