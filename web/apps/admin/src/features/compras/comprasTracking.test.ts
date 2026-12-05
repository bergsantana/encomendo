import type { Permission, SupplierOrder, TrackingRef } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { serve, summaryOf, supplierOrderAnswer, supplierOrderId, toReceiveAnswer } from './testkit'

// The supplier's "Código de rastreio" (ADR 0038) in Compras: typed with "Marcar
// como em trânsito" or later, shown with "Copiar código" and "Abrir site da
// transportadora" on the pedido de compra, in "Enviadas" and in "Receber itens".
// It is never the forecast ("Previsto").

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const buyer: Permission[] = ['order:read', 'catalog:read', 'purchase:write', 'settings:read', 'receiving:write']
const path = `*/api/v1/admin/purchasing/supplier-orders/${supplierOrderId}`

const correios: TrackingRef = {
  carrier: 'correios',
  carrierName: 'Correios',
  trackingCode: 'AA123456789BR',
  site: 'https://rastreamento.correios.com.br/',
  siteHasCode: false,
}
const other: TrackingRef = { carrier: 'other', carrierName: 'Transportadora Sul', trackingCode: 'TS-77' }

const plain = (text: string) => text.replace(/\u00a0/g, ' ')

const signedIn = () => server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions: buyer }))))

async function openOrder(order: SupplierOrder = supplierOrderAnswer()) {
  signedIn()
  server.use(http.get(path, () => HttpResponse.json(order)), ...serve().handlers)
  const app = await openApp(`/compras/pedidos/${supplierOrderId}`)
  await waitFor(() => expect(app.wrapper.text()).toContain('Itens'))
  return app
}

/** record answers a write on the pedido de compra with `answer` and collects what was sent. */
function record(method: 'post' | 'put', rest: string, answer: () => Response | SupplierOrder) {
  const sent: unknown[] = []
  server.use(
    http[method](`${path}${rest}`, async ({ request }) => {
      sent.push(await request.json())
      const result = answer()
      return result instanceof Response ? result : HttpResponse.json(result)
    }),
  )
  return sent
}

beforeEach(() => {
  vi.spyOn(window, 'open').mockReturnValue(null)
})

describe('"Marcar como em trânsito"', () => {
  it('asks in a dialog, with the optional carrier and code and the hint about the prazo', async () => {
    const { wrapper } = await openOrder()

    await button(wrapper, 'Marcar como em trânsito').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Marcar o pedido de compra C-0012 como em trânsito?')
    expect(dialog.text()).toContain('Opcional. Se o fornecedor mandou o código, guarde aqui para acompanhar. O prazo continua sendo o que o fornecedor informou.')
    expect(field(dialog, 'Transportadora').element).toBeInstanceOf(HTMLSelectElement)
    expect(field(dialog, 'Código de rastreio').element).toBeInstanceOf(HTMLInputElement)
    expect(button(dialog, 'Voltar').exists()).toBe(true)
  })

  it('sends only the version when the fields are blank', async () => {
    const { wrapper } = await openOrder()
    const sent = record('post', '/in-transit', () => supplierOrderAnswer(false, { state: 'in_transit', version: 2 }))

    await button(wrapper, 'Marcar como em trânsito').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Marcar como em trânsito').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1 }])
    expect(wrapper.text()).toContain('Itens em trânsito.')
  })

  it('sends the carrier and the code, with the name of "Outra"', async () => {
    const { wrapper } = await openOrder()
    const sent = record('post', '/in-transit', () => supplierOrderAnswer(false, { state: 'in_transit', version: 2, tracking: other }))

    await button(wrapper, 'Marcar como em trânsito').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('other')
    await field(dialog, 'Nome da transportadora').setValue('Transportadora Sul')
    await field(dialog, 'Código de rastreio').setValue('ts-77')
    await button(dialog, 'Marcar como em trânsito').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1, tracking: { carrier: 'other', carrierName: 'Transportadora Sul', trackingCode: 'ts-77' } }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('needs both once one is typed, and a Correios code in its shape', async () => {
    const { wrapper } = await openOrder()
    const sent = record('post', '/in-transit', () => supplierOrderAnswer())

    await button(wrapper, 'Marcar como em trânsito').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Código de rastreio').setValue('ABC123')
    await button(dialog, 'Marcar como em trânsito').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain('Escolha a transportadora.')

    await field(dialog, 'Transportadora').setValue('correios')
    await button(dialog, 'Marcar como em trânsito').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain('Confira o código: os dos Correios são como AA123456789BR.')
    expect(sent).toEqual([])
  })

  it('shows the API\'s refusal next to the field it names', async () => {
    const { wrapper } = await openOrder()
    record('post', '/in-transit', () =>
      HttpResponse.json({ status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'tracking.trackingCode', message: 'Use só letras, números e hífen, até 40 caracteres.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
    )

    await button(wrapper, 'Marcar como em trânsito').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('jadlog')
    await field(dialog, 'Código de rastreio').setValue('JD1')
    await button(dialog, 'Marcar como em trânsito').trigger('click')
    await flushPromises()

    expect(field(dialog, 'Código de rastreio').attributes('aria-invalid')).toBe('true')
    expect(dialog.text()).toContain('Use só letras, números e hífen, até 40 caracteres.')
  })
})

describe('the code on the pedido de compra', () => {
  it('shows "Código de rastreio: {código} ({Transportadora})" with its two actions, and "Previsto" untouched', async () => {
    const { wrapper } = await openOrder(supplierOrderAnswer(false, { tracking: correios }))

    expect(plain(wrapper.text())).toContain('Código de rastreio: AA123456789BR (Correios)')
    expect(button(wrapper, 'Copiar código').exists()).toBe(true)
    const site = wrapper.findAll('a').find((a) => a.text() === 'Abrir site da transportadora')
    expect(site?.attributes('href')).toBe('https://rastreamento.correios.com.br/')
    expect(site?.attributes('target')).toBe('_blank')
    expect(wrapper.get('.summary__promise').text()).toContain('Prazo do fornecedor')
    expect(wrapper.get('.summary__promise .date').text()).toBe('Sem prazo')
  })

  it('has no site link for "Outra"', async () => {
    const { wrapper } = await openOrder(supplierOrderAnswer(false, { tracking: other }))

    expect(plain(wrapper.text())).toContain('Código de rastreio: TS-77 (Transportadora Sul)')
    expect(wrapper.findAll('a').map((a) => a.text())).not.toContain('Abrir site da transportadora')
  })

  it('copies the code and says so, or says it could not', async () => {
    const { wrapper } = await openOrder(supplierOrderAnswer(false, { tracking: correios }))
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

    await button(wrapper, 'Copiar código').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('AA123456789BR')
    expect(wrapper.get('[aria-live=polite]').text()).toContain('Código copiado.')

    writeText.mockRejectedValue(new Error('blocked'))
    await button(wrapper, 'Copiar código').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Não foi possível copiar. Selecione o código e copie.')
  })

  it('offers "Informar código" when there is none, and saves it with the version', async () => {
    const { wrapper } = await openOrder()
    const sent = record('put', '/tracking', () => supplierOrderAnswer(false, { tracking: correios, version: 2 }))

    await button(wrapper, 'Informar código').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Código de rastreio do fornecedor')
    await field(dialog, 'Transportadora').setValue('correios')
    await field(dialog, 'Código de rastreio').setValue('AA123456789BR')
    await button(dialog, 'Salvar').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1, tracking: { carrier: 'correios', trackingCode: 'AA123456789BR' } }])
    expect(wrapper.text()).toContain('Código salvo.')
    expect(wrapper.findAll('button').map((b) => b.text())).toEqual(expect.arrayContaining(['Alterar código', 'Remover código']))
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Informar código')
  })

  it('changes the code from what it is now, and removes it with no tracking key', async () => {
    const { wrapper } = await openOrder(supplierOrderAnswer(false, { tracking: correios }))
    const sent = record('put', '/tracking', () => supplierOrderAnswer(false, { version: 2 }))

    await button(wrapper, 'Alterar código').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect((field(dialog, 'Código de rastreio').element as HTMLInputElement).value).toBe('AA123456789BR')
    await button(dialog, 'Cancelar').trigger('click')
    await button(wrapper, 'Remover código').trigger('click')
    await flushPromises()

    expect(sent).toEqual([{ version: 1 }])
    expect(wrapper.text()).toContain('Código removido.')
  })

  it('says the pedido de compra was already received when it is closed', async () => {
    const { wrapper } = await openOrder(supplierOrderAnswer(false, { tracking: correios }))
    record('put', '/tracking', () => problem(409, 'line_closed', 'Fechado'))

    await button(wrapper, 'Remover código').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('O pedido de compra já foi recebido.')
  })

  it('offers no code actions once every line is received', async () => {
    const order = supplierOrderAnswer(false, { tracking: correios })
    const { wrapper } = await openOrder({ ...order, lines: order.lines.map((line) => ({ ...line, status: 'received' as const })) })

    const labels = wrapper.findAll('button').map((b) => b.text())
    expect(labels).not.toContain('Alterar código')
    expect(labels).not.toContain('Informar código')
    expect(plain(wrapper.text())).toContain('Código de rastreio: AA123456789BR (Correios)')
  })
})

describe('the code in "Enviadas" and "Receber itens"', () => {
  it('shows "{Transportadora}: {código}" under each pedido de compra in Enviadas', async () => {
    const order = supplierOrderAnswer(false, { tracking: correios })
    signedIn()
    server.use(...serve({ orders: [summaryOf(order, { tracking: correios }), summaryOf({ ...order, id: 'other-1', number: 'C-0013' })] }).handlers)
    const { wrapper } = await openApp('/compras?tab=enviadas')
    await waitFor(() => expect(wrapper.text()).toContain('C-0012'))

    expect(plain(wrapper.text())).toContain('Correios: AA123456789BR')
    expect(wrapper.findAll('button').filter((b) => b.text() === 'Copiar código')).toHaveLength(1)
    expect(wrapper.findAll('a').filter((a) => a.text() === 'Abrir site da transportadora')).toHaveLength(1)
  })

  it('shows it under the group of its pedido de compra in Receber itens', async () => {
    const answer = toReceiveAnswer()
    const [group] = answer.groups
    if (group === undefined) throw new Error('the fixture has no group')
    signedIn()
    server.use(...serve().handlers, http.get('*/api/v1/admin/purchasing/to-receive', () => HttpResponse.json({ ...answer, groups: [{ ...group, tracking: other }, ...answer.groups.slice(1)] })))
    const { wrapper } = await openApp('/compras/receber')
    await waitFor(() => expect(wrapper.text()).toContain(group.number))

    expect(plain(wrapper.text())).toContain('Transportadora Sul: TS-77')
  })
})
