import type { Kit, KitSummary, Permission, TenantSettings } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { bancoId, bancos, brl, button, couros, field, item, readOnly, serveEm, settings, summary, writer } from './testkit'

// "Pede sinal" (ADR 0039 section 9) in Catálogo: the item's box, shown only while
// the store asks for a sinal, and the kit's derived read-only line.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const kitId = '0190f3c4-5e1a-7b2c-8d3e-000000000210'
const hintText = 'Se nenhum item do pedido pede sinal, o cliente da página da loja paga o pedido todo ao fazer o pedido, e o pedido feito pela equipe é confirmado ao ser feito. Se um pede, o pedido inteiro pede.'

function kitSummary(): KitSummary {
  return { id: kitId, name: 'Kit Café Racer', itemCount: 1, price: brl(40000), priceOnRequest: false, singleItemsTotal: brl(45000), totalDays: 20, published: true, archived: false, cover: null, version: 2 }
}

function kit(overrides: Partial<Kit> = {}): Kit {
  return {
    id: kitId, name: 'Kit Café Racer', description: '', price: brl(40000), priceOnRequest: false, singleItemsTotal: brl(45000),
    discount: brl(5000), swapDiscount: 'keep', assemblyDays: null, safetyMarginDays: null,
    days: { slowestItem: 15, assembly: 3, safetyMargin: 2, total: 20 },
    items: [{ itemId: bancoId, itemName: 'Banco de couro Scrambler', quantity: 1, swappable: false, alternativeItemIds: [], unitPrice: brl(45000), readyDays: 15, archived: false }],
    attributeValueIds: [], photos: [], published: true, archived: false, version: 2, asksDeposit: true, ...overrides,
  }
}

function serve(permissions: Permission[], store: Partial<TenantSettings> = {}) {
  server.use(
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions }))),
    todayHandler(),
    http.get('*/api/v1/admin/catalog/items', () => HttpResponse.json({ items: [summary()] })),
    http.get('*/api/v1/admin/catalog/categories', () => HttpResponse.json({ items: [bancos] })),
    http.get('*/api/v1/admin/catalog/attributes', () => HttpResponse.json({ items: [serveEm] })),
    http.get('*/api/v1/admin/suppliers', () => HttpResponse.json({ items: [couros] })),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings(store))),
    http.get('*/api/v1/admin/catalog/kits', () => HttpResponse.json({ items: [kitSummary()] })),
    http.get(`*/api/v1/admin/catalog/kits/${kitId}`, () => HttpResponse.json(kit())),
  )
}

beforeEach(() => serve(writer))

async function openItem(wrapper: VueWrapper) {
  await button(wrapper, 'Banco de couro Scrambler').trigger('click')
  await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
  await flushPromises()
  return wrapper.get('[role=dialog]')
}

async function openCatalog() {
  const app = await openApp('/catalogo')
  await waitFor(() => expect(app.wrapper.text()).toContain('Banco de couro Scrambler'))
  return app
}

describe('"Pede sinal" on the item form', () => {
  it('is checked on a new item, with its hint, while the store asks for a sinal', async () => {
    const { wrapper } = await openCatalog()

    await button(wrapper, 'Novo item').trigger('click')

    const drawer = wrapper.get('[role=dialog]')
    const box = field(drawer, 'Pede sinal')
    expect((box.element as HTMLInputElement).checked).toBe(true)
    expect(drawer.get(`#${box.attributes('aria-describedby')}`).text()).toBe(hintText)
  })

  it('is hidden while "Pedir sinal" is off, but a save keeps the item as it was', async () => {
    serve(writer, { asksDeposit: false })
    let body: Record<string, unknown> = {}
    server.use(
      http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(item({ asksDeposit: false }))),
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>
        return HttpResponse.json(item({ asksDeposit: false }))
      }),
    )
    const { wrapper } = await openCatalog()
    const drawer = await openItem(wrapper)

    expect(drawer.findAll('label').map((label) => label.text())).not.toContain('Pede sinal')
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(body.asksDeposit).toBe(false)
  })

  it('opens unchecked for an item that does not ask, and saves the change the owner makes', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(item({ asksDeposit: false }))),
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(item({ asksDeposit: true }))
      }),
    )
    const { wrapper } = await openCatalog()
    const drawer = await openItem(wrapper)

    expect((field(drawer, 'Pede sinal').element as HTMLInputElement).checked).toBe(false)
    await field(drawer, 'Pede sinal').setValue(true)
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]?.asksDeposit).toBe(true)
  })

  it('sends asksDeposit false for a new item left unchecked', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/catalog/items', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(item({ asksDeposit: false }), { status: 201 })
      }),
    )
    const { wrapper } = await openCatalog()
    await button(wrapper, 'Novo item').trigger('click')
    const drawer = wrapper.get('[role=dialog]')

    await field(drawer, 'Nome').setValue('Banco simples')
    await field(drawer, 'Preço').setValue('100')
    await field(drawer, 'Pede sinal').setValue(false)
    await field(drawer, 'Fornecedor principal').setValue(couros.id)
    await field(drawer, 'Prazo do fornecedor (dias)').setValue('12')
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]?.asksDeposit).toBe(false)
  })

  it('is read-only for a role that cannot write the catalog', async () => {
    serve(readOnly)
    server.use(http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(item())))
    const { wrapper } = await openCatalog()
    const drawer = await openItem(wrapper)

    expect(field(drawer, 'Pede sinal').attributes('disabled')).toBeDefined()
  })
})

describe('"Pede sinal" on the kit form', () => {
  async function openKit() {
    const app = await openApp('/catalogo')
    await button(app.wrapper, 'Kits').trigger('click')
    await waitFor(() => expect(app.wrapper.text()).toContain('Kit Café Racer'))
    await button(app.wrapper, 'Kit Café Racer').trigger('click')
    await waitFor(() => expect(app.wrapper.find('[role=dialog]').exists()).toBe(true))
    await flushPromises()
    return app.wrapper.get('[role=dialog]')
  }

  it('is a line, not a box: "sim (um item do kit pede)" when an item asks', async () => {
    const drawer = await openKit()

    expect(drawer.text()).toContain('Pede sinal: sim (um item do kit pede)')
    expect(drawer.findAll('label').map((label) => label.text())).not.toContain('Pede sinal')
  })

  it('says "não" when no item of the kit asks', async () => {
    server.use(http.get(`*/api/v1/admin/catalog/kits/${kitId}`, () => HttpResponse.json(kit({ asksDeposit: false }))))

    const drawer = await openKit()

    expect(drawer.text()).toContain('Pede sinal: não')
  })

  it('is left out while "Pedir sinal" is off', async () => {
    serve(writer, { asksDeposit: false })

    const drawer = await openKit()

    expect(drawer.text()).not.toContain('Pede sinal')
  })
})
