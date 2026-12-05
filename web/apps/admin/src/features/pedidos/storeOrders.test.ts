import type { Order, OrderSummary, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, link, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, orderAsAdmin, orderProblem, orderSummary, prontaEntrega, settingsUsing } from '../../testing/orders'
import { newOrderState, type OrderState, serveOrder } from './testkit'
import { waitFor } from '../../testing/waits'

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

type Role = 'owner' | 'admin' | 'staff'
const rights: Record<Role, Permission[]> = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override'],
  admin: ['order:read', 'order:write', 'order:manage'],
  staff: ['order:read', 'order:write'],
}
const signedInAs = (role: Role) => server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: rights[role] }))))


beforeEach(() => signedInAs('admin'))

/** storeBlock is the section of the order screen named "Pedido da loja", found by its heading (an h3 under "Cliente", admin v2). */
function storeBlock(wrapper: VueWrapper) {
  const found = wrapper.findAll('section').find((section) => section.element.querySelector(':scope > h3')?.textContent?.trim() === 'Pedido da loja')
  if (found === undefined) throw new Error('no store block')
  return found
}

const hasStoreBlock = (wrapper: VueWrapper) => wrapper.findAll('h3').some((heading) => heading.text() === 'Pedido da loja')

describe('"Da loja" on the order list', () => {
  const fromStore = orderSummary(encomendaMontagem, 'aguardando_sinal', { id: '0190f3c4-5e1a-7b2c-8d3e-000000000270', number: 'P-0270', origin: 'store' })
  const byTeam = orderSummary(prontaEntrega, 'separado', { id: '0190f3c4-5e1a-7b2c-8d3e-000000000271', number: 'P-0271', origin: 'admin' })
  const noOrigin = orderSummary(encomendaMontagem, 'comprando', { id: '0190f3c4-5e1a-7b2c-8d3e-000000000272', number: 'P-0272' })

  /** serve answers the list: with `origin=store` only the store orders, as the API does. */
  function serve() {
    const seen: URL[] = []
    server.use(
      http.get('*/readyz', () => HttpResponse.json({ status: 'ok' })),
      http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
      http.get('*/api/v1/admin/orders', ({ request }) => {
        const url = new URL(request.url)
        seen.push(url)
        const rows: OrderSummary[] = [fromStore, byTeam, noOrigin]
        return HttpResponse.json({ items: url.searchParams.get('origin') === 'store' ? rows.filter((row) => row.origin === 'store') : rows })
      }),
    )
    return seen
  }

  it('tags a store page order beside its number, and no other', async () => {
    serve()
    const { wrapper } = await openApp('/pedidos')
    await waitFor(() => expect(wrapper.text()).toContain('P-0270'))

    const rows = wrapper.findAll('tbody tr')
    expect(rows.map((row) => row.get('th').text().includes('Da loja'))).toEqual([true, false, false])
    expect(rows[0]?.get('th a').text()).toBe('P-0270')
  })

  it('keeps only store page orders with the filter, and asks the API for them', async () => {
    const seen = serve()
    const { wrapper, router } = await openApp('/pedidos')
    await waitFor(() => expect(wrapper.text()).toContain('P-0271'))
    expect(seen.at(-1)?.searchParams.get('origin')).toBeNull()

    await field(wrapper, 'Da loja').setValue(true)
    await flushPromises()

    expect(seen.at(-1)?.searchParams.get('origin')).toBe('store')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.text()).not.toContain('P-0271')
    expect(router.currentRoute.value.query.origin).toBe('store')

    await field(wrapper, 'Da loja').setValue(false)
    await flushPromises()
    expect(seen.at(-1)?.searchParams.get('origin')).toBeNull()
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
  })

  it('opens already filtered from the address', async () => {
    const seen = serve()
    const { wrapper } = await openApp('/pedidos?origin=store')
    await waitFor(() => expect(wrapper.text()).toContain('P-0270'))

    expect(seen.at(-1)?.searchParams.get('origin')).toBe('store')
    expect((field(wrapper, 'Da loja').element as HTMLInputElement).checked).toBe(true)
  })
})

describe('the order made on the store page', () => {
  const contact = { name: 'Ana Souza', email: 'ana@exemplo.com.br', note: 'Pode ligar depois das 18h', differsFromCustomer: true }
  const storeOrder = (overrides: Partial<Order> = {}) => newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { origin: 'store', contact, createdAt: '2026-11-28T15:00:00Z', ...overrides }))

  async function openOrder(state: OrderState, role: Role = 'admin') {
    signedInAs(role)
    serveOrder(server, state)
    const app = await openApp(`/pedidos/${state.order.id}`)
    await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
    return app
  }

  it('says when it was made, as whom, the e-mail and the note of the client', async () => {
    const { wrapper } = await openOrder(storeOrder())

    const block = storeBlock(wrapper)
    expect(block.text()).toContain('Feito pela página da loja em 28/11/2026')
    expect(block.text()).toContain('Pedido feito como Ana Souza')
    expect(block.text()).toContain('ana@exemplo.com.br')
    // The client's note stays in view in the customer panel, outside the disclosure (admin v2).
    const note = wrapper.get('.customer .note')
    expect(note.get('h3').text()).toBe('Observação do cliente')
    expect(note.text()).toContain('Pode ligar depois das 18h')
  })

  it('leaves out the name when it is the customer\'s, and the e-mail and note when none was given', async () => {
    const { wrapper } = await openOrder(storeOrder({ contact: { name: 'João Pereira', differsFromCustomer: false } }))

    const block = storeBlock(wrapper)
    expect(block.text()).toContain('Feito pela página da loja em')
    expect(block.text()).not.toContain('Pedido feito como')
    expect(wrapper.text()).not.toContain('Observação do cliente')
    expect(block.text()).not.toContain('E-mail')
  })

  it('shows no store block for an order the team made that no account holds', async () => {
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { origin: 'admin' })))

    expect(hasStoreBlock(wrapper)).toBe(false)
  })

  it('says supplier and cost are fixed at the sinal, until the team saves it', async () => {
    const { wrapper } = await openOrder(storeOrder({ sourcingPending: true }))
    expect(wrapper.text()).toContain('Fornecedor e custo são fixados no sinal.')

    const saved = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { sourcingPending: false })))
    expect(saved.wrapper.text()).not.toContain('Fornecedor e custo são fixados no sinal.')
  })
})

describe('"Desvincular da conta do cliente"', () => {
  const linked = () => newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { origin: 'store', clientLinked: true, version: 4 }))
  const newLink = 'https://wa.me/5592991234567?text=link%20novo'

  async function openOrder(state: OrderState, role: Role = 'admin') {
    signedInAs(role)
    serveOrder(server, state)
    const app = await openApp(`/pedidos/${state.order.id}`)
    await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
    return app
  }

  /** serveUnlink answers the unlink: the order out of the account, with its new link; it records every body. */
  function serveUnlink(state: OrderState, answer?: () => Response) {
    const bodies: Record<string, unknown>[] = []
    server.use(
      http.post('*/api/v1/admin/orders/:id/unlink-client', async ({ request }) => {
        bodies.push((await request.json()) as Record<string, unknown>)
        if (answer !== undefined) return answer()
        state.order = { ...state.order, clientLinked: false, version: state.order.version + 1 }
        return HttpResponse.json({ order: state.order, trackingUrl: 'https://altarpm.encomendo.com.br/p/novo', whatsappUrl: newLink })
      }),
    )
    return bodies
  }

  it('says the order is in the client\'s account, and offers Desvincular to a role that manages orders', async () => {
    const { wrapper } = await openOrder(linked())

    expect(wrapper.text()).toContain('Na conta do cliente')
    expect(button(wrapper, 'Desvincular da conta do cliente').exists()).toBe(true)
  })

  it('says it for staff too, without the button', async () => {
    const { wrapper } = await openOrder(linked(), 'staff')

    expect(wrapper.text()).toContain('Na conta do cliente')
    expect(() => button(wrapper, 'Desvincular da conta do cliente')).toThrow('no button')
  })

  it('says nothing about an account when none holds the order', async () => {
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'aguardando_sinal', { clientLinked: false })))

    expect(wrapper.text()).not.toContain('Na conta do cliente')
  })

  it('asks first, and Voltar leaves the order as it is', async () => {
    const state = linked()
    const { wrapper } = await openOrder(state)
    const bodies = serveUnlink(state)

    await button(wrapper, 'Desvincular da conta do cliente').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Desvincular?')
    expect(dialog.text()).toContain('O pedido sai de Minhas encomendas do cliente, e o link do pedido muda: quem tinha o link antigo não consegue mais abrir o pedido.')
    await button(dialog, 'Voltar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(bodies).toEqual([])
    expect(wrapper.text()).toContain('Na conta do cliente')
  })

  it('unlinks, says to send the new link, and offers it by WhatsApp', async () => {
    const state = linked()
    const { wrapper } = await openOrder(state)
    const bodies = serveUnlink(state)

    await button(wrapper, 'Desvincular da conta do cliente').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await flushPromises()

    expect(bodies).toEqual([{ version: 4 }])
    expect(wrapper.text()).toContain('Pedido desvinculado. Envie o link novo ao cliente.')
    const send = link(wrapper, 'Enviar pelo WhatsApp')
    expect(send.attributes('href')).toBe(newLink)
    expect(send.attributes('target')).toBe('_blank')
    expect(send.attributes('rel')).toBe('noopener')
    // Like "Abrir o WhatsApp", it opens through the one wa.me path, so the Android shell opens it outside.
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    await send.trigger('click')
    expect(open).toHaveBeenCalledWith(newLink, '_blank', 'noopener')
    expect(wrapper.text()).not.toContain('Na conta do cliente')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it.each(['https://outro.example/x', 'https://wa.me@outro.example/x', 'https://wa.me:8443/x'])('does not offer %s, which is not a wa.me link', async (whatsappUrl) => {
    const state = linked()
    const { wrapper } = await openOrder(state)
    serveUnlink(state, () => HttpResponse.json({ order: { ...state.order, clientLinked: false }, trackingUrl: 'https://altarpm.encomendo.com.br/p/novo', whatsappUrl }))

    await button(wrapper, 'Desvincular da conta do cliente').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Pedido desvinculado.')
    expect(() => link(wrapper, 'Enviar pelo WhatsApp')).toThrow('no link')
  })

  it('says so when another person saved first, with Recarregar', async () => {
    const state = linked()
    const { wrapper } = await openOrder(state)
    serveUnlink(state, () => orderProblem('version_conflict'))

    await button(wrapper, 'Desvincular da conta do cliente').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await flushPromises()

    expect(wrapper.get('.alert').text()).toContain('Outra pessoa alterou este pedido. Recarregue para ver a versão atual.')
    expect(button(wrapper, 'Recarregar').exists()).toBe(true)
  })

  it('says the order is no longer in an account when the API says so', async () => {
    const state = linked()
    const { wrapper } = await openOrder(state)
    serveUnlink(state, () => HttpResponse.json({ type: 'about:blank', title: 'Não vinculado', status: 409, code: 'not_linked' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } }))

    await button(wrapper, 'Desvincular da conta do cliente').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Desvincular').trigger('click')
    await flushPromises()

    expect(wrapper.get('.alert').text()).toContain('Este pedido não está mais na conta de um cliente. Recarregue para ver a situação atual.')
    expect(button(wrapper, 'Recarregar').exists()).toBe(true)
  })
})
