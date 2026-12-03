import type { Kit, KitSummary, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { bancoId, bancos, brl, button, couros, field, group, item, plain, problem, serveEm, settings, summary, writer } from './testkit'

// "Preço sob consulta" (ADR 0037) in Catálogo: the checkbox hides the price
// and sends no priceCents, lists say "Sob consulta", and the server's
// refusals show next to their fields.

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

const sobMedidaId = '0190f3c4-5e1a-7b2c-8d3e-000000000110'
const guidaoId = '0190f3c4-5e1a-7b2c-8d3e-000000000111'
const kitId = '0190f3c4-5e1a-7b2c-8d3e-000000000210'

/** onRequest is a catalog row or record as the API sends it on request: the flag and no price. */
function onRequest<T extends { price?: { cents: number; currency: string }; priceOnRequest: boolean }>(row: T): T {
  const out = { ...row, priceOnRequest: true }
  delete out.price
  return out
}

const sobMedida = onRequest(summary({ id: sobMedidaId, name: 'Banco sob medida' }))
const guidao = summary({ id: guidaoId, name: 'Guidão alto', price: brl(30000) })

function kitSummary(overrides: Partial<KitSummary> = {}): KitSummary {
  return {
    id: kitId, name: 'Kit Café Racer', itemCount: 1, price: brl(40000), priceOnRequest: false, singleItemsTotal: brl(45000),
    totalDays: 20, published: true, archived: false, cover: null, version: 2, ...overrides,
  }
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

const signedInAs = (permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions }))))

beforeEach(() => {
  signedInAs(writer)
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/catalog/items', () => HttpResponse.json({ items: [summary(), sobMedida, guidao] })),
    http.get('*/api/v1/admin/catalog/categories', () => HttpResponse.json({ items: [bancos] })),
    http.get('*/api/v1/admin/catalog/attributes', () => HttpResponse.json({ items: [serveEm] })),
    http.get('*/api/v1/admin/suppliers', () => HttpResponse.json({ items: [couros] })),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings())),
    http.get('*/api/v1/admin/catalog/kits', () => HttpResponse.json({ items: [kitSummary(), onRequest(kitSummary({ id: 'k2', name: 'Kit sob medida' }))] })),
  )
})

async function openCatalog(tab: 'Itens' | 'Kits', name: string) {
  const app = await openApp('/catalogo')
  if (tab === 'Kits') await button(app.wrapper, 'Kits').trigger('click')
  await waitFor(() => expect(app.wrapper.text()).toContain(name))
  return app
}

async function openDrawer(wrapper: VueWrapper, name: string) {
  await button(wrapper, name).trigger('click')
  await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
  await flushPromises()
  return wrapper.get('[role=dialog]')
}

const rowOf = (wrapper: VueWrapper, name: string) => plain(wrapper.findAll('tbody tr').find((row) => row.text().includes(name))?.text() ?? '')
const hint = 'O cliente vê Consultar produto e fala com a loja pelo WhatsApp. Não entra em pedidos nem kits.'

describe('the lists', () => {
  it('say "Sob consulta" where an item or kit has no price', async () => {
    const { wrapper } = await openCatalog('Itens', 'Banco sob medida')
    expect(rowOf(wrapper, 'Banco sob medida')).toContain('Sob consulta')
    expect(rowOf(wrapper, 'Guidão alto')).toContain('R$ 300,00')

    await button(wrapper, 'Kits').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Kit sob medida'))
    expect(rowOf(wrapper, 'Kit sob medida')).toContain('Sob consulta')
    expect(rowOf(wrapper, 'Kit Café Racer')).toContain('R$ 400,00')
  })
})

describe('the item form', () => {
  it('hides the price while "Preço sob consulta" is checked, and sends the flag without priceCents', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/catalog/items', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(onRequest(item()), { status: 201 })
      }),
    )
    const { wrapper } = await openCatalog('Itens', 'Banco sob medida')
    await button(wrapper, 'Novo item').trigger('click')
    const drawer = wrapper.get('[role=dialog]')
    const checkbox = field(drawer, 'Preço sob consulta')

    expect(drawer.text()).toContain(hint)
    expect(checkbox.attributes('aria-describedby')).toBeTruthy()
    expect(drawer.get(`#${checkbox.attributes('aria-describedby')}`).text()).toBe(hint)
    await field(drawer, 'Nome').setValue('Banco sob medida')
    await field(drawer, 'Preço').setValue('100')
    await checkbox.setValue(true)
    expect(drawer.findAll('label').some((label) => label.text() === 'Preço')).toBe(false)
    await field(drawer, 'Fornecedor principal').setValue(couros.id)
    await field(drawer, 'Prazo do fornecedor (dias)').setValue('12')
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toMatchObject({ name: 'Banco sob medida', priceOnRequest: true })
    expect(bodies[0]).not.toHaveProperty('priceCents')
  })

  it('opens an item on request checked, and asks for a price once it is unchecked', async () => {
    server.use(http.get(`*/api/v1/admin/catalog/items/${sobMedidaId}`, () => HttpResponse.json(onRequest(item({ id: sobMedidaId, name: 'Banco sob medida' })))))
    const { wrapper } = await openCatalog('Itens', 'Banco sob medida')
    const drawer = await openDrawer(wrapper, 'Banco sob medida')

    expect((field(drawer, 'Preço sob consulta').element as HTMLInputElement).checked).toBe(true)
    await field(drawer, 'Preço sob consulta').setValue(false)
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(field(drawer, 'Preço').attributes('aria-invalid')).toBe('true')
    expect(drawer.text()).toContain('Informe o preço.')
  })

  it('shows the refusal for an item in a kit next to "Preço sob consulta"', async () => {
    const inKit = 'Este item está em um kit. Tire-o dos kits antes de marcar Preço sob consulta.'
    server.use(
      http.get(`*/api/v1/admin/catalog/items/${bancoId}`, () => HttpResponse.json(item())),
      http.put(`*/api/v1/admin/catalog/items/${bancoId}`, () =>
        problem(400, 'invalid', 'Dados inválidos', { errors: [{ field: 'priceOnRequest', message: inKit }] }),
      ),
    )
    const { wrapper } = await openCatalog('Itens', 'Banco de couro Scrambler')
    const drawer = await openDrawer(wrapper, 'Banco de couro Scrambler')

    await field(drawer, 'Preço sob consulta').setValue(true)
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(drawer.get('[role=alert]').text()).toBe('Confira os campos destacados.')
    const checkbox = field(drawer, 'Preço sob consulta')
    expect(checkbox.attributes('aria-invalid')).toBe('true')
    const described = (checkbox.attributes('aria-describedby') ?? '').split(' ').map((id) => drawer.find(`#${id}`).text())
    expect(described).toContain(inKit)
  })
})

describe('the kit form', () => {
  it('sends a kit on request without priceCents, and offers no item on request to add or swap to', async () => {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/catalog/kits', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        return HttpResponse.json(onRequest(kit()), { status: 201 })
      }),
    )
    const { wrapper } = await openCatalog('Kits', 'Kit sob medida')
    await button(wrapper, 'Novo kit').trigger('click')
    const drawer = wrapper.get('[role=dialog]')

    const picker = field(drawer, 'Item a adicionar').findAll('option').map((option) => option.text())
    expect(picker).not.toContain('Banco sob medida')
    expect(picker).toContain('Guidão alto')
    await field(drawer, 'Nome').setValue('Kit sob medida')
    await field(drawer, 'Preço sob consulta').setValue(true)
    expect(drawer.findAll('label').some((label) => label.text() === 'Preço do kit')).toBe(false)
    await field(drawer, 'Item a adicionar').setValue(guidaoId)
    await button(drawer, 'Adicionar item').trigger('click')
    const row = group(drawer, 'Guidão alto')
    await field(row, 'Cliente pode trocar').setValue(true)
    expect(group(row, 'Pode trocar por').text()).not.toContain('Banco sob medida')
    await field(row, 'Cliente pode trocar').setValue(false)
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(bodies).toHaveLength(1)
    expect(bodies[0]).toMatchObject({ name: 'Kit sob medida', priceOnRequest: true })
    expect(bodies[0]).not.toHaveProperty('priceCents')
  })

  it('shows no discount for a kit on request, and the server\'s refusal of an item beside its row', async () => {
    const onRequestItem = 'Este item está com preço sob consulta e não pode entrar em um kit.'
    const read = onRequest(kit())
    delete read.discount
    server.use(
      http.get(`*/api/v1/admin/catalog/kits/${kitId}`, () => HttpResponse.json(read)),
      http.put(`*/api/v1/admin/catalog/kits/${kitId}`, () =>
        problem(400, 'invalid', 'Dados inválidos', { errors: [{ field: 'items[0].itemId', message: onRequestItem }] }),
      ),
    )
    const { wrapper } = await openCatalog('Kits', 'Kit Café Racer')
    const drawer = await openDrawer(wrapper, 'Kit Café Racer')

    expect((field(drawer, 'Preço sob consulta').element as HTMLInputElement).checked).toBe(true)
    expect(drawer.text()).not.toContain('Desconto do kit')
    expect(drawer.text()).toContain('Soma dos itens avulsos')
    await drawer.get('form').trigger('submit')
    await flushPromises()

    expect(group(drawer, 'Banco de couro Scrambler').text()).toContain(onRequestItem)
  })
})
