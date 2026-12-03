import type { CreatedOrder, Permission, ShippingOption, ShippingQuote } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { loadPage } from '../../pageLoad'
import { button, closeApps, field, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { brl, encomendaMontagem, joao, maria, orderAsOwner, orderAsAdmin, orderProblem, sedexChoice, settingsUsing, summaryOf } from '../../testing/orders'
import { waitFor } from '../../testing/waits'
import { farol, quoteFor, serveCatalog } from './testkit'

// "Calcular frete" in Novo pedido and Alterar pedido (ADR 0038): the options,
// taking one into "Frete", the question after the lines change, and the
// refusals of a save. The sinal leaves the frete out, and says so in Resumo.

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

const owner: Permission[] = ['order:read', 'order:write', 'order:manage', 'customer:write', 'shipping:connect']
const admin: Permission[] = ['order:read', 'order:write', 'order:manage', 'customer:write']
const signedInAs = (role: 'owner' | 'admin', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const addressId = joao.addresses[0]?.id ?? ''

function option(overrides: Partial<ShippingOption> = {}): ShippingOption {
  return { id: 'me:sedex', source: 'melhor_envio', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', price: brl(3500), days: 2, free: false, ...overrides }
}
const pac = option({ id: 'me:pac', serviceName: 'PAC', price: brl(2200), days: 6 })
const local = option({ id: 'rule:1', source: 'table', carrier: undefined, carrierName: undefined, serviceName: 'Entrega local', price: brl(0), days: 0, free: true })
const sedex = option()

function quoteOf(options: ShippingOption[], overrides: Partial<ShippingQuote> = {}): ShippingQuote {
  return { options, melhorEnvio: 'ok', hasTable: true, ...overrides }
}

interface Calls {
  shipping: Record<string, unknown>[]
  quotes: Record<string, unknown>[]
  creates: Record<string, unknown>[]
  changes: Record<string, unknown>[]
}

interface Backend {
  shippingQuote?: (body: Record<string, unknown>) => Response | ShippingQuote
  createAnswer?: () => Response
  changeAnswer?: () => Response
  order?: ReturnType<typeof orderAsAdmin>
}

function serve(backend: Backend = {}): Calls {
  const calls: Calls = { shipping: [], quotes: [], creates: [], changes: [] }
  serveCatalog(server)
  server.use(
    http.get('*/readyz', () => HttpResponse.json({ status: 'ok' })),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/customers', () => HttpResponse.json({ items: [summaryOf(joao), summaryOf(maria)] })),
    http.get('*/api/v1/admin/customers/:id', () => HttpResponse.json(joao)),
    http.get('*/api/v1/admin/orders/:id/charges', () => orderProblem('not_found')),
    http.get('*/api/v1/admin/orders/:id', () => HttpResponse.json(backend.order ?? orderAsAdmin())),
    http.post('*/api/v1/admin/orders/shipping-quote', async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>
      calls.shipping.push(body)
      const answer = backend.shippingQuote?.(body) ?? quoteOf([pac, sedex])
      return answer instanceof Response ? answer : HttpResponse.json(answer)
    }),
    http.post('*/api/v1/admin/orders/quote', async ({ request }) => {
      calls.quotes.push((await request.json()) as Record<string, unknown>)
      return HttpResponse.json(quoteFor({ freight: brl(3500), shipping: sedexChoice() }))
    }),
    http.post('*/api/v1/admin/orders', async ({ request }) => {
      calls.creates.push((await request.json()) as Record<string, unknown>)
      return backend.createAnswer?.() ?? HttpResponse.json({ order: orderAsOwner(encomendaMontagem, 'rascunho'), trackingUrl: 'https://x/p/t' } satisfies CreatedOrder, { status: 201 })
    }),
    http.put('*/api/v1/admin/orders/:id', async ({ request }) => {
      calls.changes.push((await request.json()) as Record<string, unknown>)
      return backend.changeAnswer?.() ?? HttpResponse.json({ order: backend.order ?? orderAsAdmin(), change: { paid: false, oldTotal: brl(1), newTotal: brl(1), oldDeliveryDate: '2026-12-12', newDeliveryDate: '2026-12-12', refundDue: brl(0) } })
    }),
  )
  return calls
}

async function pickFromDialog(wrapper: VueWrapper, opener: string, name: string) {
  await button(wrapper, opener).trigger('click')
  await waitFor(() => expect(wrapper.find('[role=dialog] ul button').exists()).toBe(true))
  const found = wrapper.findAll('[role=dialog] ul button').find((candidate) => candidate.text().includes(name))
  if (found === undefined) throw new Error(`no result ${name}`)
  await found.trigger('click')
  await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
}

/** deliveryForm is Novo pedido with João, a Farol LED and a delivery to his address, ready for "Calcular frete". */
async function deliveryForm() {
  const app = await openApp('/pedidos/novo')
  await waitFor(() => expect(app.wrapper.text()).toContain('Novo pedido'))
  const { wrapper } = app
  await field(wrapper, 'Buscar cliente').setValue('Joã')
  await waitFor(() => expect(wrapper.find('.results button').exists()).toBe(true))
  await wrapper.get('.results button').trigger('click')
  await waitFor(() => expect(wrapper.text()).toContain('Trocar cliente'))
  await pickFromDialog(wrapper, 'Adicionar item', farol.name)
  await field(wrapper, 'Entrega').setValue(true)
  await field(wrapper, 'Endereço').setValue(addressId)
  await waitFor(() => expect(button(wrapper, 'Calcular frete').attributes('disabled')).toBeUndefined())
  return app
}

const panel = (wrapper: VueWrapper) => wrapper.get('[role=group][aria-label="Calcular frete"]')
const panelShown = (wrapper: VueWrapper) => wrapper.find('[role=group][aria-label="Calcular frete"]').exists()
/** choose takes the option whose card names `name`; the card is the radio's label. */
async function choose(wrapper: VueWrapper, name: string): Promise<void> {
  const card = panel(wrapper).findAll('label.option').find((label) => label.text().includes(name))
  if (card === undefined) throw new Error(`no option ${name}`)
  await card.get('input').setValue(true)
}
const calculate = async (wrapper: VueWrapper) => {
  await button(panel(wrapper), 'Calcular frete').trigger('click')
  await waitFor(() => expect(panel(wrapper).find('input[type=radio]').exists() || panel(wrapper).text().includes('Nenhuma opção')).toBe(true))
}

beforeEach(() => {
  signedInAs('owner', owner)
  vi.spyOn(window, 'open').mockReturnValue(null)
})

describe('"Calcular frete"', () => {
  it('is only on a delivery, under "Endereço", and needs the items', async () => {
    serve()
    const { wrapper } = await openApp('/pedidos/novo')
    await waitFor(() => expect(wrapper.text()).toContain('Novo pedido'))
    expect(wrapper.text()).not.toContain('Calcular frete')

    await field(wrapper, 'Entrega').setValue(true)
    expect(button(panel(wrapper), 'Calcular frete').attributes('disabled')).toBeDefined()
  })

  it('asks for the address first', async () => {
    const calls = serve()
    const { wrapper } = await deliveryForm()
    await field(wrapper, 'Endereço').setValue('')

    await button(panel(wrapper), 'Calcular frete').trigger('click')
    await flushPromises()

    expect(panel(wrapper).get('[role=alert]').text()).toBe('Escolha o endereço de entrega para calcular o frete.')
    expect(calls.shipping).toEqual([])
  })

  it('quotes the lines to the CEP and UF of the address, and lists the options as the API ordered them', async () => {
    const calls = serve({ shippingQuote: () => quoteOf([local, pac, sedex]) })
    const { wrapper } = await deliveryForm()

    await calculate(wrapper)

    expect(calls.shipping).toEqual([{ lines: [{ itemId: farol.id, quantity: 1 }], cep: '69057000', state: 'AM' }])
    const options = panel(wrapper).findAll('label.option').map((label) => plain(label.text()))
    expect(options).toEqual([
      'Entrega localGrátisChega no dia em que é enviado',
      'Correios PACR$ 22,00Chega em até 6 dias úteis depois de enviado',
      'Correios SEDEXR$ 35,00Chega em até 2 dias úteis depois de enviado',
    ])
  })

  it('says "Calculando o frete…" while it asks', async () => {
    let release = () => {}
    const held = new Promise<void>((resolve) => (release = resolve))
    serve()
    server.use(
      http.post('*/api/v1/admin/orders/shipping-quote', async () => {
        await held
        return HttpResponse.json(quoteOf([sedex]))
      }),
    )
    const { wrapper } = await deliveryForm()

    // The live region is there before its text, so a screen reader announces the text when it comes.
    const live = panel(wrapper).get('[aria-live=polite]')
    expect(live.text()).toBe('')
    await button(panel(wrapper), 'Calcular frete').trigger('click')
    expect(panel(wrapper).get('[aria-live=polite]').element).toBe(live.element)
    expect(live.text()).toBe('Calculando o frete…')
    expect(button(panel(wrapper), 'Calcular frete').attributes('disabled')).toBeDefined()
    release()
    await flushPromises()
    expect(panel(wrapper).text()).not.toContain('Calculando o frete…')
  })

  it('fills "Frete" with the option, says where it came from, and sends the option\'s id and price with the order', async () => {
    const calls = serve()
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)

    await choose(wrapper, 'Correios SEDEX')
    await flushPromises()

    expect((field(wrapper, 'Frete').element as HTMLInputElement).value).toBe('35,00')
    expect(panel(wrapper).text()).toContain('Frete por Correios SEDEX')
    expect(panel(wrapper).text()).not.toContain('Frete ajustado')
    await waitFor(() => expect(calls.quotes.at(-1)?.terms).toMatchObject({ handover: 'delivery', addressId, freightCents: 3500, shippingOptionId: 'me:sedex', shippingPriceCents: 3500 }))

    await button(wrapper, 'Salvar rascunho').trigger('click')
    await flushPromises()
    expect(calls.creates[0]?.terms).toMatchObject({ freightCents: 3500, shippingOptionId: 'me:sedex', shippingPriceCents: 3500 })
  })

  it('keeps "Frete" editable and says the quote was another value', async () => {
    serve()
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios PAC')

    await field(wrapper, 'Frete').setValue('20,00')

    expect(plain(panel(wrapper).text())).toContain('Frete ajustado: a cotação era R$ 22,00.')
    await field(wrapper, 'Frete').setValue('22,00')
    expect(panel(wrapper).text()).not.toContain('Frete ajustado')
  })

  it('shows the Resumo with the option beside Frete, and that the frete is not in the sinal', async () => {
    serve()
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios SEDEX')

    await waitFor(() => expect(plain(wrapper.get('.summary').text())).toContain('FreteR$ 35,00 (Correios SEDEX)'))
    expect(wrapper.get('.summary').text()).toContain('O frete não entra no sinal.')
    // A definition list holds only groups: the hint sits in the Sinal group, never loose in the <dl>.
    expect(wrapper.get('.summary dl').findAll(':scope > p')).toHaveLength(0)
    const sinal = wrapper.findAll('.summary dl > div').find((group) => group.get('dt').text().startsWith('Sinal'))
    expect(sinal?.findAll('dd').map((dd) => dd.text())).toContain('O frete não entra no sinal.')
  })

  it('says there is no option at all, so the frete is typed', async () => {
    serve({ shippingQuote: () => quoteOf([], { melhorEnvio: 'off', hasTable: false }) })
    const { wrapper } = await deliveryForm()

    await calculate(wrapper)

    expect(panel(wrapper).text()).toContain('Nenhuma opção de frete para este CEP. Digite o frete.')
  })

  it.each([
    [quoteOf([local], { melhorEnvio: 'unavailable' }), true, 'Não foi possível calcular o frete por transportadora agora.'],
    [quoteOf([local], { melhorEnvio: 'not_connected' }), true, 'Conecte o Melhor Envio em Configurações › Envio para ver as transportadoras.'],
    [quoteOf([local], { melhorEnvio: 'not_connected' }), false, null],
    [quoteOf([local], { melhorEnvio: 'reconnect' }), true, 'Reconecte o Melhor Envio para calcular fretes.'],
    [quoteOf([local], { melhorEnvio: 'reconnect' }), false, 'O Melhor Envio da loja precisa ser reconectado pelo Dono.'],
    [quoteOf([local], { melhorEnvio: 'no_origin' }), true, 'Preencha o Endereço de envio em Configurações › Envio para calcular por transportadora.'],
    [quoteOf([local], { melhorEnvio: 'missing_packages', missing: ['Farol LED', 'Banco'] }), true, 'Sem peso e medidas: Farol LED, Banco. Preencha em Catálogo para calcular por transportadora.'],
  ])('says why Melhor Envio gave none (%#)', async (quote, asOwner, sentence) => {
    signedInAs(asOwner ? 'owner' : 'admin', asOwner ? owner : admin)
    serve({ shippingQuote: () => quote })
    const { wrapper } = await deliveryForm()

    await calculate(wrapper)

    const text = panel(wrapper).text()
    if (sentence === null) {
      expect(text).not.toContain('Conecte o Melhor Envio')
      expect(text).not.toContain('reconectado')
    } else expect(text).toContain(sentence)
    // The store's own option still shows beside the line.
    expect(text).toContain('Entrega local')
  })

  it('shows the refusal of the quote', async () => {
    serve({ shippingQuote: () => orderProblem('not_found') })
    const { wrapper } = await deliveryForm()

    await button(panel(wrapper), 'Calcular frete').trigger('click')
    await flushPromises()

    expect(panel(wrapper).find('[role=alert]').exists()).toBe(true)
  })
})

describe('"Os itens mudaram. Recalcular frete?"', () => {
  it('shows after the lines change and leaves the frete alone, until it is recalculated', async () => {
    const calls = serve()
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios SEDEX')
    expect(panel(wrapper).text()).not.toContain('Os itens mudaram.')

    await wrapper.get('.lines input[inputmode], .lines input').setValue('2')
    await flushPromises()

    expect(panel(wrapper).text()).toContain('Os itens mudaram. Recalcular frete?')
    expect((field(wrapper, 'Frete').element as HTMLInputElement).value).toBe('35,00')
    await button(panel(wrapper), 'Recalcular frete').trigger('click')
    await waitFor(() => expect(calls.shipping).toHaveLength(2))
    expect(calls.shipping[1]?.lines).toEqual([{ itemId: farol.id, quantity: 2 }])
  })

  it('is answered by "Manter R$ {valor}", and the frete goes on as it is', async () => {
    serve()
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios SEDEX')
    await wrapper.get('.lines input').setValue('2')
    await flushPromises()

    await button(panel(wrapper), 'Manter R$ 35,00').trigger('click')

    expect(panel(wrapper).text()).not.toContain('Os itens mudaram.')
    expect((field(wrapper, 'Frete').element as HTMLInputElement).value).toBe('35,00')
  })
})

describe('saving', () => {
  it('shows the new options and the new price when the frete moved, and sends it again on the next save', async () => {
    let first = true
    const calls = serve({
      createAnswer: () => {
        if (!first) return HttpResponse.json({ order: orderAsOwner(encomendaMontagem, 'rascunho'), trackingUrl: 'https://x/p/t' }, { status: 201 })
        first = false
        return HttpResponse.json({ status: 409, code: 'shipping_quote_changed', title: 'Mudou', shippingQuote: quoteOf([option({ price: brl(4100) }), pac]) }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })
      },
    })
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios SEDEX')

    await button(wrapper, 'Salvar rascunho').trigger('click')
    await flushPromises()

    expect(wrapper.get('form [role=alert]').text()).toContain('O frete mudou. Confira o novo valor e salve de novo.')
    expect((field(wrapper, 'Frete').element as HTMLInputElement).value).toBe('41,00')
    expect(panel(wrapper).findAll('label.option').map((label) => plain(label.text()))[0]).toContain('R$ 41,00')

    await button(wrapper, 'Salvar rascunho').trigger('click')
    await flushPromises()
    expect(calls.creates[1]?.terms).toMatchObject({ freightCents: 4100, shippingOptionId: 'me:sedex', shippingPriceCents: 4100 })
  })

  it('says the option is gone and asks for another', async () => {
    serve({ createAnswer: () => orderProblem('invalid') })
    server.use(
      http.post('*/api/v1/admin/orders', () => HttpResponse.json({ status: 409, code: 'shipping_option_gone', title: 'Sumiu' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } })),
    )
    const { wrapper } = await deliveryForm()
    await calculate(wrapper)
    await choose(wrapper, 'Correios SEDEX')

    await button(wrapper, 'Salvar rascunho').trigger('click')
    await flushPromises()

    expect(wrapper.get('form [role=alert]').text()).toContain('Esta opção de frete não está mais disponível. Escolha outra.')
    expect(panel(wrapper).text()).not.toContain('Frete por')
    expect(panel(wrapper).findAll('input[type=radio]').every((radio) => !(radio.element as HTMLInputElement).checked)).toBe(true)
  })
})

describe('Alterar pedido', () => {
  // The order holds a Farol LED, which has no required option, so the form can be saved as it opens.
  const base = orderAsAdmin()
  const changing = (shipping = sedexChoice(), overrides = {}) =>
    orderAsAdmin(encomendaMontagem, 'rascunho', {
      handover: 'delivery',
      freight: brl(3500),
      shipping,
      address: joao.addresses[0] ?? null,
      items: base.items.map((item) => ({ ...item, catalogItemId: farol.id, name: farol.name })),
      ...overrides,
    })

  it('opens with the frete the order took, and says the items changed when the server calls it stale', async () => {
    const order = changing(sedexChoice({ stale: true }))
    serve({ order })
    const { wrapper } = await openApp(`/pedidos/${order.id}/alterar`)
    await waitFor(() => expect(wrapper.text()).toContain('Alterar pedido'))
    await waitFor(() => expect(panelShown(wrapper)).toBe(true))

    expect(panel(wrapper).text()).toContain('Frete por Correios SEDEX')
    expect(panel(wrapper).text()).toContain('Os itens mudaram. Recalcular frete?')
    expect(plain(panel(wrapper).text())).toContain('Manter R$ 35,00')
  })

  it('leaves the choice out of the save when nobody recalculated, so the order keeps its own', async () => {
    const order = changing()
    const calls = serve({ order })
    const { wrapper } = await openApp(`/pedidos/${order.id}/alterar`)
    await waitFor(() => expect(wrapper.text()).toContain('Salvar alterações'))
    await waitFor(() => expect(panelShown(wrapper)).toBe(true))
    expect(panel(wrapper).text()).not.toContain('Os itens mudaram.')

    await button(wrapper, 'Salvar alterações').trigger('click')
    await flushPromises()

    const terms = calls.changes[0]?.terms as Record<string, unknown>
    expect(terms).not.toHaveProperty('shippingOptionId')
    expect(terms).not.toHaveProperty('removeShipping')
  })

  it('drops the order\'s choice when it is switched to a pickup', async () => {
    const order = changing()
    const calls = serve({ order })
    const { wrapper } = await openApp(`/pedidos/${order.id}/alterar`)
    await waitFor(() => expect(panelShown(wrapper)).toBe(true))

    await field(wrapper, 'Retirada na loja').setValue(true)
    await button(wrapper, 'Salvar alterações').trigger('click')
    await flushPromises()

    expect(calls.changes[0]?.terms).toMatchObject({ handover: 'pickup', removeShipping: true })
  })
})
