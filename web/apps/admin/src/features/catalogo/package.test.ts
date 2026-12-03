import type { Item, Kit, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { bancoId, bancos, brl, button, couros, field, group, item, problem, serveEm, settings, summary, writer } from './testkit'

// "Peso e medidas" (ADR 0038) in Catálogo: four fields, all or none, on an
// item and on a kit; blank sends null, and the server's refusals show next to
// their fields.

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

const box = { weightGrams: 1200, heightCm: 20, widthCm: 30, lengthCm: 40 }

function kit(overrides: Partial<Kit> = {}): Kit {
  return {
    id: kitId, name: 'Kit Café Racer', description: '', price: brl(40000), priceOnRequest: false, singleItemsTotal: brl(45000),
    discount: brl(5000), swapDiscount: 'keep', assemblyDays: null, safetyMarginDays: null,
    days: { slowestItem: 15, assembly: 3, safetyMargin: 2, total: 20 },
    items: [{ itemId: bancoId, itemName: 'Banco de couro Scrambler', quantity: 1, swappable: false, alternativeItemIds: [], unitPrice: brl(45000), readyDays: 15, archived: false }],
    attributeValueIds: [], photos: [], published: true, archived: false, version: 2, asksDeposit: true, ...overrides,
  }
}

const signedInAs = (permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions }))))

beforeEach(() => {
  signedInAs(writer)
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/catalog/items', () => HttpResponse.json({ items: [summary()] })),
    http.get('*/api/v1/admin/catalog/categories', () => HttpResponse.json({ items: [bancos] })),
    http.get('*/api/v1/admin/catalog/attributes', () => HttpResponse.json({ items: [serveEm] })),
    http.get('*/api/v1/admin/suppliers', () => HttpResponse.json({ items: [couros] })),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings())),
    http.get('*/api/v1/admin/catalog/kits', () =>
      HttpResponse.json({ items: [{ id: kitId, name: 'Kit Café Racer', itemCount: 1, price: brl(40000), priceOnRequest: false, singleItemsTotal: brl(45000), totalDays: 20, published: true, archived: false, cover: null, version: 2 }] }),
    ),
  )
})

async function openDrawer(wrapper: VueWrapper, name: string) {
  await button(wrapper, name).trigger('click')
  await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
  await flushPromises()
  return wrapper.get('[role=dialog]')
}

async function openItem(read: Item) {
  server.use(http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(read)))
  const app = await openApp('/catalogo')
  await waitFor(() => expect(app.wrapper.text()).toContain('Banco de couro Scrambler'))
  return { ...app, drawer: await openDrawer(app.wrapper, 'Banco de couro Scrambler') }
}

async function openKit(read: Kit) {
  server.use(http.get(`*/api/v1/admin/catalog/kits/${kitId}`, () => HttpResponse.json(read)))
  const app = await openApp('/catalogo')
  await button(app.wrapper, 'Kits').trigger('click')
  await waitFor(() => expect(app.wrapper.text()).toContain('Kit Café Racer'))
  return { ...app, drawer: await openDrawer(app.wrapper, 'Kit Café Racer') }
}

async function fillBox(drawer: VueWrapper | ReturnType<VueWrapper['get']>, values: Record<string, string>) {
  const scope = group(drawer, 'Peso e medidas')
  for (const [label, value] of Object.entries(values)) await field(scope, label).setValue(value)
}

describe('"Peso e medidas" on an item', () => {
  it('shows the four fields with the hint, blank for an item without a package', async () => {
    const { drawer } = await openItem(item())

    const scope = group(drawer, 'Peso e medidas')
    expect(scope.text()).toContain('Com a embalagem. Sem peso e medidas, o item não entra no cálculo por transportadora.')
    for (const label of ['Peso (g)', 'Altura (cm)', 'Largura (cm)', 'Comprimento (cm)']) {
      expect((field(scope, label).element as HTMLInputElement).value).toBe('')
    }
  })

  it('opens with the package the item has and sends it back as numbers', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(item({ package: box }))
      }),
    )
    const { drawer } = await openItem(item({ package: box }))
    const scope = group(drawer, 'Peso e medidas')
    expect((field(scope, 'Peso (g)').element as HTMLInputElement).value).toBe('1200')

    await field(scope, 'Altura (cm)').setValue('25')
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]?.package).toEqual({ weightGrams: 1200, heightCm: 25, widthCm: 30, lengthCm: 40 })
  })

  it('sends null when every field is cleared, so the stored package goes', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(item())
      }),
    )
    const { drawer } = await openItem(item({ package: box }))

    await fillBox(drawer, { 'Peso (g)': '', 'Altura (cm)': '', 'Largura (cm)': '', 'Comprimento (cm)': '' })
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toHaveProperty('package', null)
  })

  it('refuses a half-filled group before calling, and a weight or side out of range', async () => {
    let called = false
    server.use(
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, () => {
        called = true
        return HttpResponse.json(item())
      }),
    )
    const { drawer } = await openItem(item())

    await fillBox(drawer, { 'Peso (g)': '500' })
    await drawer.get('form').trigger('submit')
    await flushPromises()
    expect(group(drawer, 'Peso e medidas').text()).toContain('Preencha peso, altura, largura e comprimento, ou deixe todos em branco.')

    await fillBox(drawer, { 'Peso (g)': '100001', 'Altura (cm)': '201', 'Largura (cm)': '10', 'Comprimento (cm)': '10' })
    await drawer.get('form').trigger('submit')
    await flushPromises()
    const scope = group(drawer, 'Peso e medidas')
    expect(scope.text()).toContain('Use um peso de 1 g a 100 kg.')
    expect(scope.text()).toContain('Use de 1 a 200 cm.')
    expect(field(scope, 'Peso (g)').attributes('aria-invalid')).toBe('true')
    expect(called).toBe(false)
  })

  it('shows the server\'s refusal next to the field it names', async () => {
    server.use(
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, () =>
        problem(400, 'invalid', 'Dados inválidos', { errors: [{ field: 'package.lengthCm', message: 'Use de 1 a 200 cm.' }] }),
      ),
    )
    const { drawer } = await openItem(item({ package: box }))

    await drawer.get('form').trigger('submit')
    await flushPromises()

    const scope = group(drawer, 'Peso e medidas')
    expect(field(scope, 'Comprimento (cm)').attributes('aria-invalid')).toBe('true')
    expect(scope.text()).toContain('Use de 1 a 200 cm.')
  })

  it('is read-only for a role without catalog:write', async () => {
    signedInAs(['catalog:read', 'settings:read'])
    const { drawer } = await openItem(item({ package: box }))

    expect((field(group(drawer, 'Peso e medidas'), 'Peso (g)').element as HTMLInputElement).matches(':disabled')).toBe(true)
  })
})

describe('"Peso e medidas" on a kit', () => {
  it('says to leave it blank to use the kit\'s items, and to fill it only for one box', async () => {
    const { drawer } = await openKit(kit())

    const scope = group(drawer, 'Peso e medidas')
    expect(scope.text()).toContain('Deixe em branco para usar os itens do kit.')
    expect(scope.text()).toContain('Preencha só se o kit vai numa caixa só.')
  })

  it('sends the kit\'s own box, or null when it is blank', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.put(`*/api/v1/admin/catalog/kits/${kitId}`, async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(kit())
      }),
    )
    const { drawer } = await openKit(kit())

    await drawer.get('form').trigger('submit')
    await flushPromises()
    await fillBox(drawer, { 'Peso (g)': '3000', 'Altura (cm)': '30', 'Largura (cm)': '40', 'Comprimento (cm)': '50' })
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies[0]).toHaveProperty('package', null)
    expect(bodies[1]?.package).toEqual({ weightGrams: 3000, heightCm: 30, widthCm: 40, lengthCm: 50 })
  })

  it('refuses a half-filled group', async () => {
    const { drawer } = await openKit(kit())

    await fillBox(drawer, { 'Altura (cm)': '30' })
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(group(drawer, 'Peso e medidas').text()).toContain('Preencha peso, altura, largura e comprimento, ou deixe todos em branco.')
  })
})
