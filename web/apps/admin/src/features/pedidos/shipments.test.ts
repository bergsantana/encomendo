import type { Order, OrderShipments, Permission, Shipment } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession, problem } from '../../testing/fixtures'
import { brl, correiosRef, encomendaMontagem, orderAsAdmin, orderAsOwner, prontaEntrega, sedexChoice, shipmentOf, shipmentsOf } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { newOrderState, type OrderState, serveOrder } from './testkit'

// "Envio" on the order screen (ADR 0038): the frete the order took, each
// package with its code, state and events, the label's cost for the Dono only,
// and "Comprar etiqueta", "Imprimir etiqueta", "Cancelar etiqueta", "Informar
// código de rastreio", "Remover código" and "Enviar código pelo WhatsApp".

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(loadPage).mockClear()
  vi.restoreAllMocks()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

type Role = 'owner' | 'admin' | 'staff' | 'viewer'
const rights: Record<Role, Permission[]> = {
  owner: ['order:read', 'order:write', 'order:manage', 'order:override', 'shipping:buy', 'shipping:connect'],
  admin: ['order:read', 'order:write', 'order:manage', 'shipping:buy'],
  staff: ['order:read', 'order:write'],
  viewer: ['order:read'],
}

const plain = (text: string) => text.replace(/\u00a0/g, ' ')

/** delivered is a delivery order in `status`, with the carrier frete it took unless overridden. */
function deliveryState(status = 'pronto', overrides: Partial<Order> = {}, workflow = encomendaMontagem, owner = false): OrderState {
  const make = owner ? orderAsOwner : orderAsAdmin
  return newOrderState(make(workflow, status, { handover: 'delivery', freight: brl(3500), shipping: sedexChoice(), ...overrides }))
}

async function openOrder(state: OrderState, role: Role = 'admin') {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: rights[role] }))))
  serveOrder(server, state)
  vi.spyOn(window, 'open').mockReturnValue(null)
  const app = await openApp(`/pedidos/${state.order.id}`)
  await waitFor(() => expect(app.wrapper.text()).toContain(state.order.number))
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando o envio…'))
  await flushPromises()
  return app
}

const envio = (wrapper: VueWrapper) => wrapper.get('section[aria-label="Envio"]')
const labelsOf = (wrapper: Pick<VueWrapper, 'findAll'>) => wrapper.findAll('button').map((b) => b.text())

const label = (overrides: Partial<Shipment> = {}) => shipmentOf({ tracking: correiosRef, ...overrides })
const typed = shipmentOf({ id: '0190f3c4-5e1a-7b2c-8d3e-000000000902', kind: 'typed', state: 'posted', serviceName: undefined, tracking: correiosRef })

describe('who sees "Envio"', () => {
  it('is only on a delivery order', async () => {
    const { wrapper } = await openOrder(newOrderState(orderAsAdmin(encomendaMontagem, 'pronto')))

    expect(wrapper.find('section[aria-label="Envio"]').exists()).toBe(false)
  })

  it('shows the frete the order took with the carrier days as their own line, and the charged value', async () => {
    const { wrapper } = await openOrder(deliveryState('pronto', { freight: brl(3200) }))

    const text = plain(envio(wrapper).text())
    expect(text).toContain('Frete: Correios SEDEX, R$ 32,00')
    expect(text).toContain('Chega em até 2 dias úteis depois de enviado')
  })

  it('says the items changed when the choice is stale, with "Alterar pedido" for whoever may', async () => {
    const stale = deliveryState('rascunho', { shipping: sedexChoice({ stale: true }), editable: 'free' })
    const { wrapper } = await openOrder(stale)

    expect(envio(wrapper).text()).toContain('Os itens mudaram. Recalcular frete?')
    expect(envio(wrapper).get('a').attributes('href')).toBe(`/pedidos/${stale.order.id}/alterar`)
    expect(envio(wrapper).get('a').text()).toBe('Alterar pedido')
  })

  it.each([
    ['admin', ['Comprar etiqueta', 'Informar código de rastreio']],
    ['owner', ['Comprar etiqueta', 'Informar código de rastreio']],
    ['staff', ['Informar código de rastreio']],
    ['viewer', []],
  ] as const)('offers the %s: %j', async (role, expected) => {
    const state = deliveryState()
    state.shipments = shipmentsOf()
    const { wrapper } = await openOrder(state, role)

    const buttons = labelsOf(envio(wrapper)).filter((name) => name === 'Comprar etiqueta' || name === 'Informar código de rastreio')
    expect(buttons.sort()).toEqual([...expected].sort())
  })
})

describe('"Comprar etiqueta" and why it cannot be used', () => {
  it('is disabled with its reason beside it until the order is ready', async () => {
    const state = deliveryState('em_montagem')
    state.shipments = shipmentsOf()
    const { wrapper } = await openOrder(state)

    expect(button(envio(wrapper), 'Comprar etiqueta').attributes('disabled')).toBeDefined()
    expect(envio(wrapper).text()).toContain('A etiqueta pode ser comprada quando o pedido estiver pronto.')
  })

  it('asks for a frete by carrier when the order took the store\'s own rule', async () => {
    const state = deliveryState('pronto', { shipping: sedexChoice({ source: 'table', carrier: undefined, carrierName: undefined, serviceName: 'Entrega local' }) })
    state.shipments = shipmentsOf()
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).toContain('Este pedido não tem frete por transportadora. Calcule o frete em Alterar pedido.')
    expect(button(envio(wrapper), 'Comprar etiqueta').attributes('disabled')).toBeDefined()
  })

  it.each([
    ['none', 'Conecte o Melhor Envio em Configurações › Envio.'],
    ['needs_reconnect', 'Reconecte o Melhor Envio para calcular fretes.'],
  ] as const)('says what to do when the store is %s', async (connection, reason) => {
    const state = deliveryState()
    state.shipments = shipmentsOf([], { connection })
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).toContain(reason)
    expect(button(envio(wrapper), 'Comprar etiqueta').attributes('disabled')).toBeDefined()
  })

  it('is ready to use on a ready order with a carrier frete and a connected store, in any workflow', async () => {
    const state = deliveryState('separado', {}, prontaEntrega)
    state.shipments = shipmentsOf()
    const { wrapper } = await openOrder(state)

    expect(button(envio(wrapper), 'Comprar etiqueta').attributes('disabled')).toBeUndefined()
    expect(envio(wrapper).text()).not.toContain('A etiqueta pode ser comprada')
  })

  it('is gone once a label was bought and not cancelled', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label()])
    const { wrapper } = await openOrder(state)

    expect(labelsOf(envio(wrapper))).not.toContain('Comprar etiqueta')
  })
})

describe('with Melhor Envio off on the server', () => {
  it('offers no "Comprar etiqueta" and no hint to connect, while a typed code still works', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([], { connection: 'none', melhorEnvioEnabled: false })
    const { wrapper } = await openOrder(state)

    expect(labelsOf(envio(wrapper))).not.toContain('Comprar etiqueta')
    expect(envio(wrapper).text()).not.toContain('Conecte o Melhor Envio')
    expect(labelsOf(envio(wrapper))).toContain('Informar código de rastreio')
  })

  it('keeps today\'s hint when the switch is on and the store is not connected', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([], { connection: 'none', melhorEnvioEnabled: true })
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).toContain('Conecte o Melhor Envio em Configurações › Envio.')
  })
})

describe('the buy dialog', () => {
  const ready = () => {
    const state = deliveryState('pronto', { address: { id: 'a1', label: 'Casa', cep: '69050000', street: 'Rua das Flores', number: '10', complement: '', district: 'Centro', city: 'Manaus', state: 'AM' } })
    state.shipments = shipmentsOf()
    return state
  }

  it('names the service, the recipient and where the money comes from, without the CPF field', async () => {
    const { wrapper } = await openOrder(ready())

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Comprar etiqueta')
    expect(dialog.text()).toContain('Correios SEDEX para Manaus/AM')
    expect(dialog.text()).toContain('Para: João Pereira, Rua das Flores, 10 - Centro - Manaus/AM')
    expect(dialog.text()).toContain('Sem nota, a etiqueta sai com declaração de conteúdo.')
    expect(dialog.text()).toContain('O valor sai do saldo da loja no Melhor Envio.')
    expect(dialog.findAll('label').map((l) => l.text())).not.toContain('CPF de quem recebe')
  })

  it('buys with the key of the action, keeps it for a retry, and offers "Imprimir etiqueta" afterwards', async () => {
    const state = ready()
    const bought = shipmentOf()
    state.answers.label = () => HttpResponse.json({ shipments: [bought] }, { status: 201 })
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Chave da nota fiscal').setValue('3519 0612 3456 7800 0123 5500 1000 0000 0110 0000 0016')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()

    expect(state.calls.label?.[0]?.body).toEqual({ invoiceKey: '35190612345678000123550010000000011000000016' })
    expect(state.calls.label?.[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(wrapper.get('[role=dialog]').text()).toContain('Etiqueta comprada. Imprima e cole no pacote.')
    await button(wrapper.get('[role=dialog]'), 'Imprimir etiqueta').trigger('click')
    await flushPromises()
    expect(state.calls.print).toHaveLength(1)
    expect(window.open).toHaveBeenCalledWith('https://melhorenvio.com.br/imprimir/1', '_blank', 'noopener')
  })

  it('says how many labels a cart made, one per volume', async () => {
    const state = ready()
    state.answers.label = () => HttpResponse.json({ shipments: [shipmentOf(), shipmentOf({ id: 'second', volume: 2 })] }, { status: 201 })
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Comprar etiqueta').trigger('click')
    await flushPromises()

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('2 etiquetas compradas, uma por volume.')
    const prints = dialog.findAll('button').filter((b) => b.text() === 'Imprimir etiqueta')
    expect(prints).toHaveLength(2)
    expect(prints.map((b) => b.attributes('aria-label'))).toEqual(['Imprimir etiqueta 1 de 2', 'Imprimir etiqueta 2 de 2'])
    expect(prints.map((b) => b.classes().includes('enc-button--primary'))).toEqual([true, false])
  })

  it('asks for the recipient\'s CPF up front when the order\'s choice says the carrier needs it', async () => {
    const state = ready()
    state.order = { ...state.order, shipping: sedexChoice({ needsRecipientDocument: true }) }
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Esta transportadora pede o CPF de quem recebe.')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain('Informe o CPF de quem recebe. Esta transportadora pede.')
    expect(state.calls.label).toBeUndefined()

    await field(dialog, 'CPF de quem recebe').setValue('529.982.247-25')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()
    expect(state.calls.label?.[0]?.body).toEqual({ recipientDocument: '52998224725' })
  })

  it('never asks for the recipient\'s CPF when the order keeps its own document, even for a carrier that needs one', async () => {
    const state = ready()
    state.order = { ...state.order, document: { kind: 'cpf', masked: '***.982.247-**', value: '52998224725' }, shipping: sedexChoice({ needsRecipientDocument: true }) }
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.findAll('label').map((l) => l.text())).not.toContain('CPF de quem recebe')
    expect(dialog.text()).not.toContain('Esta transportadora pede o CPF de quem recebe.')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()

    expect(state.calls.label?.[0]?.body).toEqual({})
  })

  it('asks for the recipient\'s CPF only when the carrier does, after the API says so', async () => {
    const state = ready()
    let first = true
    state.answers.label = () => {
      if (first) {
        first = false
        return HttpResponse.json({ status: 400, code: 'invalid', title: 'Dados inválidos', errors: [{ field: 'recipientDocument', message: 'Informe o CPF de quem recebe. Esta transportadora pede.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } })
      }
      return HttpResponse.json({ shipments: [shipmentOf()] }, { status: 201 })
    }
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Comprar etiqueta').trigger('click')
    await flushPromises()

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Esta transportadora pede o CPF de quem recebe. Ele vai só para o Melhor Envio; o Encomendo não guarda.')
    await field(dialog, 'CPF de quem recebe').setValue('123')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()
    expect(dialog.text()).toContain('Confira o CPF de quem recebe.')
    expect(state.calls.label).toHaveLength(1)

    await field(dialog, 'CPF de quem recebe').setValue('529.982.247-25')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()
    expect(state.calls.label?.[1]?.body).toEqual({ recipientDocument: '52998224725' })
  })

  it('checks the length of the nota fiscal\'s key before calling', async () => {
    const state = ready()
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Chave da nota fiscal').setValue('123')
    await button(dialog, 'Comprar etiqueta').trigger('click')
    await flushPromises()

    expect(dialog.text()).toContain('A chave da nota fiscal tem 44 números.')
    expect(state.calls.label).toBeUndefined()
  })

  it('says the balance is short, with a way to the Melhor Envio', async () => {
    const state = ready()
    state.answers.label = () => problem(409, 'shipping_balance', 'Saldo')
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Comprar etiqueta').trigger('click')
    await flushPromises()

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('[role=alert]').text()).toContain('Saldo insuficiente no Melhor Envio. Adicione saldo e tente de novo.')
    expect(dialog.findAll('a').find((a) => a.text() === 'Abrir o Melhor Envio')?.attributes('href')).toBe('https://melhorenvio.com.br')
  })

  it.each([
    ['provider_unavailable', 'Não foi possível falar com o Melhor Envio agora. Tente de novo em instantes.'],
    ['label_state', 'Este pedido não pode ter etiqueta agora.'],
    ['shipping_no_origin', 'Preencha o Endereço de envio em Configurações › Envio.'],
    ['conflict', 'Esta ação ainda está sendo feita. Tente de novo em instantes.'],
  ])('says %s in the design document\'s words', async (code, text) => {
    const state = ready()
    state.answers.label = () => problem(code === 'provider_unavailable' ? 503 : 409, code, 'Título do servidor')
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Comprar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Comprar etiqueta').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toContain(text)
  })
})

describe('each package', () => {
  it('shows the state in icon and word, the code with its two actions, and the events with date and time', async () => {
    const state = deliveryState('entregue', {})
    state.shipments = shipmentsOf([label({ state: 'delivered', events: [{ kind: 'posted', at: '2026-12-03T13:30:00Z' }, { kind: 'delivered', at: '2026-12-05T18:00:00Z' }] })])
    const { wrapper } = await openOrder(state)

    const text = plain(envio(wrapper).text())
    expect(text).toContain('Correios SEDEX')
    expect(text).toContain('Entregue')
    expect(text).toContain('Código de rastreio: AA123456789BR (Correios)')
    expect(text).toContain('Postado em 03/12/2026 às 10:30')
    expect(text).toContain('Entregue em 05/12/2026 às 15:00')
    expect(envio(wrapper).find('[role=group] svg').exists()).toBe(true)
    expect(button(envio(wrapper), 'Copiar código').exists()).toBe(true)
    expect(envio(wrapper).findAll('a').find((a) => a.text() === 'Abrir site da transportadora')?.attributes('href')).toBe('https://rastreamento.correios.com.br/')
  })

  it.each([
    ['cart', 'Etiqueta no carrinho'],
    ['paid', 'Etiqueta paga'],
    ['generated', 'Etiqueta pronta para imprimir'],
    ['posted', 'Postado'],
    ['undelivered', 'Não entregue'],
    ['cancelled', 'Cancelada'],
  ] as const)('words the state %s', async (state, words) => {
    const order = deliveryState()
    order.shipments = shipmentsOf([label({ state })])
    const { wrapper } = await openOrder(order)

    expect(plain(envio(wrapper).text())).toContain(words)
  })

  it('promises the code within a business day while the carrier has not given it', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([shipmentOf({ state: 'paid' })])
    const { wrapper } = await openOrder(state)

    expect(envio(wrapper).text()).toContain('O código de rastreio aparece até 1 dia útil depois da postagem.')
    expect(envio(wrapper).text()).not.toContain('Copiar código')
  })

  it('has no site link for "Outra", and copies the code, or says it could not', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([{ ...typed, tracking: { carrier: 'other', carrierName: 'Transportadora Sul', trackingCode: 'TS-77' }, carrier: 'other', carrierName: 'Transportadora Sul' }])
    const { wrapper } = await openOrder(state)
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })

    expect(envio(wrapper).findAll('a').map((a) => a.text())).not.toContain('Abrir site da transportadora')
    await button(envio(wrapper), 'Copiar código').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('TS-77')
    expect(envio(wrapper).get('[aria-live=polite]').text()).toBe('Código copiado.')

    writeText.mockRejectedValue(new Error('blocked'))
    await button(envio(wrapper), 'Copiar código').trigger('click')
    await flushPromises()
    expect(envio(wrapper).get('[role=alert]').text()).toBe('Não foi possível copiar. Selecione o código e copie.')
  })

  it('shows the label\'s cost to the Dono only', async () => {
    const withCost = shipmentOf({ labelCost: brl(2890) })
    const owner = deliveryState('pronto', {}, encomendaMontagem, true)
    owner.shipments = shipmentsOf([withCost], { labelCostTotal: brl(2890) })
    const { wrapper } = await openOrder(owner, 'owner')
    expect(plain(envio(wrapper).text())).toContain('Custo da etiqueta: R$ 28,90')

    const admin = deliveryState()
    admin.shipments = shipmentsOf([shipmentOf()])
    const second = await openOrder(admin, 'admin')
    expect(second.wrapper.text()).not.toContain('Custo da etiqueta')
  })
})

describe('"Remuneração por postagem" and "Ganho no frete" (ADR 0040)', () => {
  it('shows the fee and the frete earned as the API sent them, to the Dono', async () => {
    const owner = deliveryState('pronto', {}, encomendaMontagem, true)
    owner.shipments = shipmentsOf([shipmentOf({ labelCost: brl(2890) })], { labelCostTotal: brl(2890), postingFee: brl(530), freightEarned: brl(610) })
    const { wrapper } = await openOrder(owner, 'owner')

    const text = plain(envio(wrapper).text())
    expect(text).toContain('Remuneração por postagem: R$ 5,30')
    expect(text).toContain('Ganho no frete: R$ 6,10')
  })

  it('shows a frete earned below zero as the API sent it', async () => {
    const owner = deliveryState('pronto', {}, encomendaMontagem, true)
    owner.shipments = shipmentsOf([shipmentOf({ labelCost: brl(4000) })], { labelCostTotal: brl(4000), freightEarned: brl(-500) })
    const { wrapper } = await openOrder(owner, 'owner')

    const text = plain(envio(wrapper).text())
    expect(text).toContain('Ganho no frete: -R$ 5,00')
    expect(text).not.toContain('Remuneração por postagem')
  })

  it('shows only the fee before a label is bought', async () => {
    const owner = deliveryState('pronto', {}, encomendaMontagem, true)
    owner.shipments = shipmentsOf([], { labelCostTotal: brl(0), postingFee: brl(530) })
    const { wrapper } = await openOrder(owner, 'owner')

    const text = plain(envio(wrapper).text())
    expect(text).toContain('Remuneração por postagem: R$ 5,30')
    expect(text).not.toContain('Ganho no frete')
  })

  it('shows neither when the answer has neither, as every other role gets it', async () => {
    const admin = deliveryState()
    admin.shipments = shipmentsOf([shipmentOf()])
    const { wrapper } = await openOrder(admin, 'admin')

    expect(wrapper.text()).not.toContain('Remuneração por postagem')
    expect(wrapper.text()).not.toContain('Ganho no frete')
  })
})

describe('the actions of a package', () => {
  it('keeps two actions as buttons: a typed code can be sent on WhatsApp or removed', async () => {
    const state = deliveryState('entregue')
    state.shipments = shipmentsOf([typed])
    const { wrapper } = await openOrder(state)

    const names = labelsOf(envio(wrapper))
    expect(names).toEqual(expect.arrayContaining(['Enviar código pelo WhatsApp', 'Remover código']))
    expect(names).not.toContain('Mais ações')
    expect(names).not.toContain('Imprimir etiqueta')
  })

  it('puts the three actions of a label behind "Mais ações"', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label()])
    const { wrapper } = await openOrder(state)

    expect(labelsOf(envio(wrapper))).not.toContain('Imprimir etiqueta')
    await button(envio(wrapper), 'Mais ações').trigger('click')
    expect(labelsOf(envio(wrapper))).toEqual(expect.arrayContaining(['Imprimir etiqueta', 'Cancelar etiqueta', 'Enviar código pelo WhatsApp']))
  })

  it('opens the label\'s page in a new tab, and keeps a link when the browser would not', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label({ tracking: undefined })])
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Imprimir etiqueta').trigger('click')
    await flushPromises()

    expect(window.open).toHaveBeenCalledWith('https://melhorenvio.com.br/imprimir/1', '_blank', 'noopener')
    expect(envio(wrapper).findAll('a').find((a) => a.text() === 'Abrir a etiqueta')?.attributes('href')).toBe('https://melhorenvio.com.br/imprimir/1')
  })

  it('says it could not open a label address that is not a web page', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label({ tracking: undefined })])
    state.answers.print = () => HttpResponse.json({ url: 'javascript:alert(1)' })
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Imprimir etiqueta').trigger('click')
    await flushPromises()

    expect(window.open).not.toHaveBeenCalled()
    expect(envio(wrapper).get('[role=alert]').text()).toBe('Não foi possível abrir a etiqueta agora. Tente de novo em instantes.')
  })

  it('asks before cancelling a label, and says the money goes back', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label({ tracking: undefined })])
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Cancelar etiqueta').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Cancelar a etiqueta? O valor volta para o saldo da loja no Melhor Envio.')
    await button(dialog, 'Voltar').trigger('click')
    expect(state.calls.cancelLabel).toBeUndefined()

    await button(envio(wrapper), 'Cancelar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Cancelar etiqueta').trigger('click')
    await flushPromises()

    expect(state.calls.cancelLabel).toHaveLength(1)
    await waitFor(() => expect(envio(wrapper).find('[role=status]').exists()).toBe(true))
    expect(envio(wrapper).get('[role=status]').text()).toBe('Etiqueta cancelada.')
  })

  it('keeps the dialog open with the reason when the label was already posted', async () => {
    const state = deliveryState()
    state.shipments = shipmentsOf([label({ tracking: undefined })])
    state.answers.cancelLabel = () => problem(409, 'shipment_state', 'Postada')
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Cancelar etiqueta').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Cancelar etiqueta').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('A etiqueta já foi postada e não pode ser cancelada.')
  })

  it('offers no cancelling once the label was posted, and no actions to a viewer', async () => {
    const posted = deliveryState('entregue')
    posted.shipments = shipmentsOf([label({ state: 'posted' })])
    const { wrapper } = await openOrder(posted)
    expect(labelsOf(envio(wrapper))).not.toContain('Cancelar etiqueta')
    expect(labelsOf(envio(wrapper))).toEqual(expect.arrayContaining(['Imprimir etiqueta', 'Enviar código pelo WhatsApp']))

    const viewer = deliveryState('entregue')
    viewer.shipments = shipmentsOf([label({ state: 'posted' })])
    const second = await openOrder(viewer, 'viewer')
    expect(labelsOf(envio(second.wrapper))).not.toContain('Imprimir etiqueta')
    expect(labelsOf(envio(second.wrapper))).not.toContain('Enviar código pelo WhatsApp')
  })

  it('opens the wa.me message of the API for "Enviar código pelo WhatsApp"', async () => {
    const state = deliveryState('entregue')
    state.shipments = shipmentsOf([typed])
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Enviar código pelo WhatsApp').trigger('click')
    await flushPromises()

    expect(window.open).toHaveBeenCalledWith('https://wa.me/5592991234567?text=codigo', '_blank', 'noopener')
  })
})

describe('"Informar código de rastreio" and "Remover código"', () => {
  it('types the code with the order\'s version, says so, and shows the shipment the API answers', async () => {
    const state = deliveryState('pronto')
    state.shipments = shipmentsOf([])
    state.answers.code = () => {
      state.shipments = shipmentsOf([typed])
      return HttpResponse.json({ order: { ...state.order, version: 2 }, shipment: typed }, { status: 201 })
    }
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Informar código de rastreio').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Informar código de rastreio')
    await field(dialog, 'Transportadora').setValue('correios')
    await field(dialog, 'Código de rastreio').setValue('aa123456789br')
    await button(dialog, 'Salvar').trigger('click')
    await flushPromises()

    expect(state.calls.code?.[0]?.body).toEqual({ tracking: { carrier: 'correios', trackingCode: 'aa123456789br' }, version: 1 })
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    expect(envio(wrapper).get('[role=status]').text()).toBe('Código de rastreio salvo.')
    expect(plain(envio(wrapper).text())).toContain('Código de rastreio: AA123456789BR (Correios)')
    expect(labelsOf(envio(wrapper))).toContain('Enviar código pelo WhatsApp')
  })

  it.each([
    [{ carrier: '', name: '', code: '' }, ['Escolha a transportadora.', 'Informe o código de rastreio.']],
    [{ carrier: 'other', name: '', code: 'X1' }, ['Informe o nome da transportadora.']],
    [{ carrier: 'jadlog', name: '', code: 'a b' }, ['Use só letras, números e hífen, até 40 caracteres.']],
    [{ carrier: 'correios', name: '', code: 'ABC123' }, ['Confira o código: os dos Correios são como AA123456789BR.']],
  ])('checks %j before calling', async (typedIn, messages) => {
    const state = deliveryState('pronto')
    state.shipments = shipmentsOf([])
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Informar código de rastreio').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    if (typedIn.carrier !== '') await field(dialog, 'Transportadora').setValue(typedIn.carrier)
    if (typedIn.carrier === 'other') await field(dialog, 'Nome da transportadora').setValue(typedIn.name)
    await field(dialog, 'Código de rastreio').setValue(typedIn.code)
    await button(dialog, 'Salvar').trigger('click')
    await flushPromises()

    for (const message of messages) expect(dialog.text()).toContain(message)
    expect(state.calls.code).toBeUndefined()
  })

  it('says the code is only for orders with delivery when the API refuses', async () => {
    const state = deliveryState('pronto')
    state.shipments = shipmentsOf([])
    state.answers.code = () => problem(409, 'order_not_editable', 'x')
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Informar código de rastreio').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    await field(dialog, 'Transportadora').setValue('jadlog')
    await field(dialog, 'Código de rastreio').setValue('JD1')
    await button(dialog, 'Salvar').trigger('click')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('O código de rastreio é só para pedidos com entrega.')
  })

  it('asks "Remover o código {código}?" and removes only after "Remover"', async () => {
    const state = deliveryState('entregue')
    state.shipments = shipmentsOf([typed])
    state.answers.removeCode = () => {
      state.shipments = shipmentsOf([])
      return new HttpResponse(null, { status: 204 })
    }
    const { wrapper } = await openOrder(state)

    await button(envio(wrapper), 'Remover código').trigger('click')
    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.text()).toContain('Remover o código AA123456789BR?')
    await button(dialog, 'Voltar').trigger('click')
    expect(state.calls.removeCode).toBeUndefined()

    await button(envio(wrapper), 'Remover código').trigger('click')
    await button(wrapper.get('[role=dialog]'), 'Remover').trigger('click')
    await flushPromises()

    expect(state.calls.removeCode).toHaveLength(1)
    await waitFor(() => expect(envio(wrapper).find('[role=status]').exists()).toBe(true))
    expect(envio(wrapper).get('[role=status]').text()).toBe('Código removido.')
    expect(envio(wrapper).text()).not.toContain('AA123456789BR')
  })
})

describe('the read of the shipments', () => {
  it('says why it failed and reads again on "Tentar de novo"', async () => {
    const state = deliveryState()
    let tries = 0
    server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'admin', permissions: rights.admin }))))
    serveOrder(server, state)
    server.use(
      http.get('*/api/v1/admin/orders/:id/shipments', () => {
        tries += 1
        return tries === 1 ? problem(500, 'internal', 'Erro') : HttpResponse.json({ shipments: [label()], connection: 'connected', melhorEnvioEnabled: true } satisfies OrderShipments)
      }),
    )
    const { wrapper } = await openApp(`/pedidos/${state.order.id}`)
    await waitFor(() => expect(envio(wrapper).text()).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    await button(envio(wrapper), 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(plain(envio(wrapper).text())).toContain('Código de rastreio: AA123456789BR (Correios)')
  })
})
