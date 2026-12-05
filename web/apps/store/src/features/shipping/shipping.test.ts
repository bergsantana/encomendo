import type { StorePage, StoreQuote } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { clientSession } from '../../api'
import { useCartStore } from '../../stores/cart'
import { button, buttonNamed, field, link, openStore, problem, type Seen, say, serveSession, serveStore, settle, typeDocument } from '../../testing/app'
import {
  asOrder,
  clientSessionOf,
  ids,
  looseItem,
  money,
  optionItem,
  placedOrder,
  quoteOf,
  seatKit,
  shipment,
  shippingOption,
  shippingQuote,
  storeCatalog,
  storePage,
  storeTracking,
} from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  clientSession.clear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const mirrorEntry = { name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }
const localRule = 'rule-0190f3c4-5e1a-7b2c-8d3e-0000000000aa'

/** saveCart puts a cart in this tab, as an earlier visit of the same tab left it. */
function saveCart(handover = 'delivery', entries = [mirrorEntry]): void {
  sessionStorage.setItem('encomendo:store:altarpm:cart', JSON.stringify({ entries, handover, seen: null }))
}

interface QuoteBody {
  lines: unknown[]
  handover: string
  shipping?: { cep: string; optionId: string }
}

/** priced is the server's quote of one R$ 80,00 mirror, with the frete of the option the body names: only the server adds it. */
function priced(body: unknown): StoreQuote {
  const { handover, shipping } = body as QuoteBody
  const option = shipping === undefined ? undefined : shippingQuote().options.find((candidate) => candidate.id === shipping.optionId)
  if (shipping !== undefined && option === undefined) return quoteOf({ shippingGone: true, freightToAgree: handover === 'delivery' })
  const total = 8000 + (option?.price.cents ?? 0)
  return quoteOf({
    total: money(total),
    deposit: money(4000),
    freightToAgree: handover === 'delivery' && option === undefined,
    ...(option === undefined ? {} : { freight: option.price, shipping: { name: option.name, days: option.days } }),
  })
}

const buildOnly = (): StorePage => storePage({ sections: { kits: false, build: true, tracking: false } })

describe.each([
  ['the home page', '/'],
  ['Monte o seu', '/monte'],
])('Calcular frete on the item detail of %s', (_name, path) => {
  async function openDetail(name = 'Espelho retrovisor') {
    const seen = serveStore(server, { page: buildOnly(), catalog: storeCatalog({ items: [looseItem(), optionItem()] }), shipping: shippingQuote() })
    const opened = await openStore(path)
    const trigger = opened.wrapper.findAll('h3 button').find((candidate) => candidate.text() === name)
    if (trigger === undefined) throw new Error(`no card named ${name}`)
    await trigger.trigger('click')
    return { ...opened, seen }
  }

  it('asks the CEP with the words of the design and the way to find it', async () => {
    const { wrapper } = await openDetail()

    expect(say(wrapper.get('[role="dialog"]'))).toContain('Calcular frete')
    expect(say(wrapper.get('[role="dialog"]'))).toContain('Só números, como 69050000.')
    const find = link(wrapper, 'Não sei meu CEP')
    expect(find.attributes('href')).toMatch(/^https:\/\/buscacepinter\.correios\.com\.br\//)
    expect(find.attributes('target')).toBe('_blank')
    expect(find.attributes('rel')).toContain('noopener')
  })

  it('refuses a CEP that is not 8 digits without asking the server', async () => {
    const { wrapper, seen } = await openDetail()

    await field(wrapper, 'CEP').setValue('6905')
    await button(wrapper, 'Calcular').trigger('click')

    expect(say(wrapper)).toContain('Confira o CEP: use 8 dígitos.')
    expect(seen.shippings).toHaveLength(0)
  })

  it('quotes the one line being looked at and shows each option with its price and carrier days', async () => {
    const { wrapper, seen } = await openDetail()

    await field(wrapper, 'CEP').setValue('69050-000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    expect(seen.shippings[0]?.body).toEqual({ lines: [{ itemId: ids.item, quantity: 1 }], cep: '69050000' })
    const text = say(wrapper)
    expect(text).toContain('Entrega local')
    expect(text).toContain('R$ 15,00')
    expect(text).toContain('Chega em até 1 dia útil depois de enviado')
    expect(text).toContain('R$ 35,90')
    expect(text).toContain('Chega em até 2 dias úteis depois de enviado')
    expect(text).toContain('O prazo da transportadora começa quando o pedido sai da loja.')
    // The detail only informs: nothing is chosen there.
    expect(wrapper.get('[role="dialog"]').find('input[type="radio"]').exists()).toBe(false)
  })

  it('shows "Grátis" for a free option and "Chega no dia em que é enviado" for no days', async () => {
    const { wrapper } = await openDetail()
    server.use(http.post('*/api/v1/store/shipping/quote', () => HttpResponse.json(shippingQuote({ options: [shippingOption({ id: 'rule-1', name: 'Retirada combinada', price: money(0), days: 0, free: true })] }))))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Retirada combinada'))

    expect(say(wrapper)).toContain('Grátis')
    expect(say(wrapper)).toContain('Chega no dia em que é enviado')
  })

  // "Remuneração por postagem" and "Ganho no frete" are the Dono's (ADR 0040):
  // the server prices the fee into each Melhor Envio option and the store page
  // shows only that final frete, even if a quote answer leaked the parts.
  it('shows only the final frete of an option, never a posting fee a quote answer leaked', async () => {
    const { wrapper } = await openDetail()
    const leaky = { ...shippingOption({ id: 'me-2', name: 'Correios SEDEX', price: money(2939), days: 2 }), fee: money(449), postingFee: money(449), freightEarned: money(4123) }
    server.use(http.post('*/api/v1/store/shipping/quote', () => HttpResponse.json({ ...shippingQuote({ options: [] }), options: [leaky], postingFee: { basisPoints: 1000, fixed: money(200) } })))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    const text = say(wrapper)
    expect(text).toContain('R$ 29,39')
    expect(text).not.toContain('R$ 4,49')
    expect(text).not.toContain('R$ 41,23')
    expect(text).not.toContain('R$ 2,00')
    expect(text).not.toMatch(/Remuneração por postagem|Ganho no frete|10%/)
  })

  it('says "Frete a combinar com a loja" when there is no option at all', async () => {
    const { wrapper } = await openDetail()
    server.use(http.post('*/api/v1/store/shipping/quote', () => HttpResponse.json({ options: [], carrierFailed: false, toAgree: true })))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Frete a combinar com a loja'))
    expect(say(wrapper)).toContain('A loja combina o frete com você pelo WhatsApp.')
  })

  it('keeps the store\'s own options and says the carriers could not be reached', async () => {
    const { wrapper } = await openDetail()
    server.use(http.post('*/api/v1/store/shipping/quote', () => HttpResponse.json(shippingQuote({ options: shippingQuote().options.slice(0, 1), carrierFailed: true }))))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Não foi possível calcular o frete por transportadora agora.'))
    expect(say(wrapper)).toContain('Entrega local')
    expect(say(wrapper)).not.toContain('Frete a combinar com a loja')
  })

  it('words a failed quote and the limit of tries', async () => {
    const { wrapper } = await openDetail()
    server.use(http.post('*/api/v1/store/shipping/quote', () => problem(503, 'unavailable')))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Não foi possível calcular o frete agora. Tente de novo.'))

    server.use(http.post('*/api/v1/store/shipping/quote', () => problem(429, 'rate_limited', {}, { 'Retry-After': '120' })))
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Muitas consultas de frete. Tente de novo em 2 minutos.'))
  })

  it('says a refusal that is not about the CEP in the failure words, and one about the CEP next to the field', async () => {
    const { wrapper } = await openDetail()
    server.use(http.post('*/api/v1/store/shipping/quote', () => problem(400, 'invalid', { errors: [{ field: 'lines[0].quantity', message: 'Confira a quantidade.' }] })))

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Não foi possível calcular o frete agora. Tente de novo.'))
    expect(say(wrapper)).not.toContain('Confira o CEP: use 8 dígitos.')

    server.use(http.post('*/api/v1/store/shipping/quote', () => problem(400, 'invalid', { errors: [{ field: 'cep', message: 'CEP inválido.' }] })))
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Confira o CEP: use 8 dígitos.'))
    expect(say(wrapper)).not.toContain('Não foi possível calcular o frete agora.')
  })

  it('shows "Calculando o frete…" while it asks', async () => {
    const { wrapper } = await openDetail()
    let release: () => void = () => undefined
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    server.use(
      http.post('*/api/v1/store/shipping/quote', async () => {
        await gate
        return HttpResponse.json(shippingQuote())
      }),
    )

    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(wrapper.get('[aria-live="polite"]').text()).toBe('Calculando o frete…'))
    release()
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
  })

  it('waits for a required option the detail cannot choose, and asks nothing', async () => {
    const { wrapper, seen } = await openDetail('Capa de banco')

    expect(say(wrapper.get('[role="dialog"]'))).toContain('Escolha Cor da capa para calcular o frete.')
    await field(wrapper, 'CEP').setValue('69050000')
    expect(button(wrapper, 'Calcular').attributes('disabled')).toBeDefined()
    expect(seen.shippings).toHaveLength(0)
  })

  it('has no block for an item on request, which is never sold', async () => {
    serveStore(server, { page: buildOnly(), catalog: storeCatalog({ items: [looseItem({ name: 'Escapamento', price: undefined, priceOnRequest: true, inquiryUrl: 'https://wa.me/5592991234567' })] }) })
    const { wrapper } = await openStore(path)
    await wrapper.findAll('h3 button').find((candidate) => candidate.text() === 'Escapamento')?.trigger('click')

    expect(say(wrapper.get('[role="dialog"]'))).not.toContain('Calcular frete')
  })

  it('keeps the CEP in this tab only, and never the options', async () => {
    const { wrapper, seen } = await openDetail()
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    await button(wrapper, 'Fechar').trigger('click')
    expect(seen.shippings).toHaveLength(1)
    expect(sessionStorage.getItem('encomendo:store:altarpm:cep')).toBe('"69050000"')
  })
})

describe('Calcular frete on the kit detail', () => {
  const kitPath = `/kits/${ids.kit}`

  it('waits for the required option, then quotes the kit as chosen, swaps and options included', async () => {
    const seen = serveStore(server, { shipping: shippingQuote() })
    const { wrapper } = await openStore(kitPath)

    expect(say(wrapper)).toContain('Escolha Cor da costura para calcular o frete.')
    await field(wrapper, 'CEP').setValue('69050-000')
    expect(button(wrapper, 'Calcular').attributes('disabled')).toBeDefined()

    await wrapper.findAll('input[type="radio"]')[0]?.setValue(true)
    await waitFor(() => expect(say(wrapper)).not.toContain('para calcular o frete.'))
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    expect(seen.shippings[0]?.body).toEqual({ lines: [{ kitId: ids.kit, options: [{ itemId: ids.seat, optionId: ids.option, choiceId: ids.red }] }], cep: '69050000' })
    expect(say(wrapper)).toContain('Chega em até 2 dias úteis depois de enviado')
  })

  it('has no block for a kit on request', async () => {
    serveStore(server, { catalog: storeCatalog({ kits: [seatKit({ price: undefined, priceOnRequest: true, inquiryUrl: 'https://wa.me/5592991234567' })] }) })
    const { wrapper } = await openStore(`/kits/${ids.kit}`)

    expect(say(wrapper)).not.toContain('Calcular frete')
  })
})

describe('Frete in Seu pedido', () => {
  it('asks the CEP of a delivery, lists the options and sends the choice with the quote, never a price', async () => {
    saveCart()
    const seen = serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('Total'))

    await field(wrapper, 'CEP').setValue('69050-000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    expect(say(wrapper)).toContain('Chega em até 2 dias úteis depois de enviado')

    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))

    const asked = seen.quotes.map((quote) => quote.body as QuoteBody).find((body) => body.shipping !== undefined)
    expect(asked?.shipping).toEqual({ cep: '69050000', optionId: 'me-1' })
    expect(JSON.stringify(asked)).not.toMatch(/price|freight|cents/)
    // The total with the frete is the server's; the sinal does not count it.
    expect(say(wrapper)).toContain('TotalR$ 115,90')
    expect(say(wrapper)).toContain('Sinal para confirmar')
    expect(say(wrapper)).toContain('R$ 40,00 (50%)')
    expect(say(wrapper)).toContain('O frete não entra no sinal.')
    expect(say(wrapper)).toContain('Chega em até 2 dias úteis depois de enviado')
  })

  it('goes back to the options with "Trocar", and the total loses the frete until another is chosen', async () => {
    saveCart()
    serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper } = await openStore('/pedido')
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))

    await button(wrapper, 'Trocar').trigger('click')

    expect(wrapper.findAll('input[type="radio"]').length).toBe(2)
    await waitFor(() => expect(say(wrapper)).toContain('TotalR$ 80,00'))
    await wrapper.get(`input[type="radio"][value="${localRule}"]`).setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Entrega local): R$ 15,00'))
    expect(say(wrapper)).toContain('TotalR$ 95,00')
  })

  it('says the option is gone when the server stops offering it, and offers the options again', async () => {
    saveCart()
    const seen = serveStore(server, {
      quote: (body) => {
        const { shipping } = body as QuoteBody
        return shipping === undefined ? priced(body) : quoteOf({ shippingGone: true, freightToAgree: true })
      },
      shipping: shippingQuote(),
    })
    const { wrapper } = await openStore('/pedido')
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)

    await waitFor(() => expect(say(wrapper)).toContain('Esta opção de frete não está mais disponível. Escolha outra.'))
    expect(wrapper.findAll('input[type="radio"]').length).toBe(2)
    expect(seen.quotes.length).toBeGreaterThanOrEqual(2)
  })

  it('offers "Calcular frete" to a pickup, and choosing an option makes the order a delivery', async () => {
    saveCart('pickup')
    const seen = serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('Total'))

    expect(say(wrapper)).toContain('Calcular frete')
    expect(say(wrapper)).not.toContain('O frete não entra no sinal.')
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)

    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))
    expect(say(wrapper)).toContain('O frete não entra no sinal.')
    const asked = seen.quotes.map((quote) => quote.body as QuoteBody).find((body) => body.shipping !== undefined)
    expect(asked?.handover).toBe('delivery')
  })

  it('asks the options again when the lines change after a quote, so the prices are the cart\'s', async () => {
    saveCart('delivery', [mirrorEntry, { name: 'Manopla', line: { itemId: ids.grip, quantity: 1 } }])
    const seen = serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper } = await openStore('/pedido')
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    expect(seen.shippings).toHaveLength(1)

    await buttonNamed(wrapper, 'Remover Espelho retrovisor').trigger('click')

    await waitFor(() => expect(seen.shippings).toHaveLength(2))
    expect((seen.shippings[1]?.body as { lines: unknown[] }).lines).toEqual([{ itemId: ids.grip, quantity: 1 }])
  })

  it('drops the chosen frete when an item is added on another page, and asks the options again on return', async () => {
    saveCart()
    const seen = serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper, router } = await openStore('/pedido')
    await field(wrapper, 'CEP').setValue('69050000')
    await button(wrapper, 'Calcular').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))

    await router.push('/')
    await settle()
    useCartStore().addItem({ id: ids.grip, name: 'Manopla' })
    await router.push('/pedido')

    await waitFor(() => expect(seen.shippings).toHaveLength(2))
    expect((seen.shippings[1]?.body as { lines: unknown[] }).lines).toEqual([
      { itemId: ids.item, quantity: 1 },
      { itemId: ids.grip, quantity: 1 },
    ])
    await waitFor(() => expect(say(wrapper)).toContain('Seu pedido mudou. Escolha o frete de novo.'))
    expect(say(wrapper)).not.toContain('Frete (Correios SEDEX)')
    await waitFor(() => expect(say(wrapper)).toContain('TotalR$ 80,00'))
    expect(wrapper.get('input[type="radio"][value="me-1"]').element).toHaveProperty('checked', false)
  })
})

describe('Frete in Finalizar', () => {
  /** serveOrders answers the order route and records what it received. */
  function serveOrders(...answers: (() => Response)[]): Seen[] {
    const seen: Seen[] = []
    let at = 0
    server.use(
      http.post('*/api/v1/store/orders', async ({ request }) => {
        seen.push({ url: new URL(request.url), body: await request.json(), key: request.headers.get('Idempotency-Key') })
        const answer = answers[Math.min(at, answers.length - 1)]
        at += 1
        return answer?.() ?? problem(500, 'internal')
      }),
    )
    return seen
  }

  async function openCheckout(shipping = shippingQuote(), cep = '69050-000') {
    saveCart()
    sessionStorage.setItem('encomendo:store:altarpm:cep', JSON.stringify(cep))
    const seen = serveStore(server, { quote: priced, shipping })
    const opened = await openStore('/finalizar')
    await waitFor(() => expect(say(opened.wrapper)).toContain('Sinal para confirmar'))
    await field(opened.wrapper, 'Nome').setValue('Ana')
    await field(opened.wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(opened.wrapper, '52998224725')
    await field(opened.wrapper, 'Rua').setValue('Rua A')
    await field(opened.wrapper, 'Cidade').setValue('Manaus')
    await opened.wrapper.get('select').setValue('AM')
    return { ...opened, seen }
  }

  it('fills the CEP from the one typed in Seu pedido and lists the options to choose from', async () => {
    const { wrapper, seen } = await openCheckout()

    expect((field(wrapper, 'CEP').element as HTMLInputElement).value).toBe('69050-000')
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    expect(seen.shippings[0]?.body).toMatchObject({ cep: '69050000' })
    expect(say(wrapper)).toContain('Chega em até 1 dia útil depois de enviado')
    expect(wrapper.findAll('input[type="radio"][name]').filter((radio) => radio.attributes('value')?.startsWith('me-') || radio.attributes('value')?.startsWith('rule-'))).toHaveLength(2)
    // Finalizar asks the client's own CPF or CNPJ (ADR 0042), but never the CPF "de quem recebe": the label takes the order's document.
    expect(say(wrapper)).not.toContain('CPF de quem')
  })

  it('refuses to send until an option is chosen, then sends its id and never a price', async () => {
    const { wrapper } = await openCheckout()
    const orders = serveOrders(() => HttpResponse.json(placedOrder({ freight: money(3590), shipping: { name: 'Correios SEDEX', days: 2 }, total: money(11590) }), { status: 201 }))
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Escolha uma opção de frete.')
    expect(orders).toHaveLength(0)

    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))
    await waitFor(() => expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined())
    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await waitFor(() => expect(orders).toHaveLength(1))

    const body = asOrder(orders[0]?.body)
    expect(body.shippingOptionId).toBe('me-1')
    expect(body.address?.cep).toBe('69050000')
    expect(body.expected.totalCents).toBe(11590)
    expect(JSON.stringify(body)).not.toMatch(/"(freight|price)"/)
  })

  it('shows the frete on "Pedido feito", outside the sinal', async () => {
    const { wrapper } = await openCheckout()
    serveOrders(() => HttpResponse.json(placedOrder({ freight: money(3590), shipping: { name: 'Correios SEDEX', days: 2 }, total: money(11590) }), { status: 201 }))
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined())
    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Frete R$ 35,90 (Correios SEDEX), chega em até 2 dias úteis depois de enviado')
    expect(say(wrapper)).toContain('R$ 40,00')
  })

  it('says "Frete a combinar com a loja" and sends no option when the store has none', async () => {
    const { wrapper } = await openCheckout({ options: [], carrierFailed: false, toAgree: true })
    const orders = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await waitFor(() => expect(say(wrapper)).toContain('Frete a combinar com a loja'))

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await waitFor(() => expect(orders).toHaveLength(1))

    expect(asOrder(orders[0]?.body).shippingOptionId).toBeUndefined()
    expect(say(wrapper)).toContain('Frete a combinar com a loja')
  })

  it('keeps the table options and says the carriers failed', async () => {
    const { wrapper } = await openCheckout(shippingQuote({ options: shippingQuote().options.slice(0, 1), carrierFailed: true }))

    await waitFor(() => expect(say(wrapper)).toContain('Não foi possível calcular o frete por transportadora agora.'))
    expect(say(wrapper)).toContain('Entrega local')
    expect(say(wrapper)).not.toContain('Correios SEDEX')
  })

  it('asks again when the CEP changes and says the choice was dropped', async () => {
    const { wrapper, seen } = await openCheckout()
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 35,90'))

    await field(wrapper, 'CEP').setValue('01310-100')

    await waitFor(() => expect(seen.shippings.length).toBeGreaterThanOrEqual(2))
    await waitFor(() => expect(say(wrapper)).toContain('O CEP mudou. Escolha o frete de novo.'))
    expect(seen.shippings.at(-1)?.body).toMatchObject({ cep: '01310100' })
    expect(wrapper.get('input[type="radio"][value="me-1"]').element).toHaveProperty('checked', false)
  })

  it('shows the new quote when the frete moved on the server, and sends again', async () => {
    const { wrapper } = await openCheckout()
    const moved = quoteOf({ total: money(12090), deposit: money(4000), freight: money(4090), shipping: { name: 'Correios SEDEX', days: 2 } })
    const orders = serveOrders(
      () => problem(409, 'store_quote_changed', { quote: moved }),
      () => HttpResponse.json(placedOrder(), { status: 201 }),
    )
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined())

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Algo mudou no seu pedido. Confira o resumo e envie de novo.'))
    expect(say(wrapper)).toContain('Frete (Correios SEDEX): R$ 40,90')
    expect(say(wrapper)).toContain('TotalR$ 120,90')
    await waitFor(() => expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined())
    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await waitFor(() => expect(orders).toHaveLength(2))
    expect(asOrder(orders[1]?.body).expected.totalCents).toBe(12090)
  })

  it('says the option is gone and offers the options again', async () => {
    const { wrapper } = await openCheckout()
    serveOrders(() => problem(409, 'shipping_option_gone'))
    await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
    await wrapper.get('input[type="radio"][value="me-1"]').setValue(true)
    await waitFor(() => expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined())

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Esta opção de frete não está mais disponível. Escolha outra.'))
    // The page quotes again after the refusal: wait for the new options, not
    // only the notice, or a slow run still shows "Calculando o frete…".
    await waitFor(() => expect(wrapper.find('input[type="radio"][value="me-1"]').exists()).toBe(true))
    expect(wrapper.get('input[type="radio"][value="me-1"]').element).toHaveProperty('checked', false)
  })

  it('shows the server\'s refusal of a missing option next to the frete', async () => {
    const { wrapper } = await openCheckout({ options: [], carrierFailed: false, toAgree: true })
    serveOrders(() => problem(400, 'invalid', { errors: [{ field: 'shippingOptionId', message: 'Escolha uma opção de frete.' }] }))
    await waitFor(() => expect(say(wrapper)).toContain('Frete a combinar com a loja'))

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Escolha uma opção de frete.'))
  })

  it('asks no frete for a pickup', async () => {
    saveCart('pickup')
    const seen = serveStore(server, { quote: priced, shipping: shippingQuote() })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))

    expect(seen.shippings).toHaveLength(0)
    expect(say(wrapper)).not.toContain('Opções de frete')
  })
})

describe('Envio on Acompanhar pedido', () => {
  const posted = () =>
    storeTracking({
      handover: 'delivery',
      freight: money(3590),
      shipping: { name: 'Correios SEDEX', days: 2 },
      total: money(11590),
      shipments: [
        shipment({
          events: [
            { kind: 'posted', at: '2026-12-05T17:35:00Z' },
            { kind: 'out_for_delivery', at: '2026-12-07T12:10:00Z' },
            { kind: 'delivered', at: '2026-12-07T19:40:00Z' },
          ],
        }),
      ],
    })

  function stubClipboard(): ReturnType<typeof vi.fn> {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    return writeText
  }

  function serveOrder(tracking = posted()): void {
    serveStore(server)
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(tracking)))
  }

  it('shows the carrier, the code, its two buttons and the events, and the frete in Pagamento', async () => {
    serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const text = say(wrapper)
    expect(text).toContain('Envio')
    expect(text).toContain('Transportadora: Correios SEDEX')
    expect(text).toContain('Código de rastreio: AA123456789BR')
    expect(text).toContain('Frete R$ 35,90 (Correios SEDEX)')
    expect(text).toMatch(/Postado em .*\d{2}\/12\/2026 às \d{2}:\d{2}/)
    expect(text).toContain('Saiu para entrega em')
    expect(text).toContain('Entregue em')
    const open = link(wrapper, 'Abrir site da transportadora')
    expect(open.attributes('href')).toBe('https://rastreamento.correios.com.br/app/index.php')
    expect(open.attributes('target')).toBe('_blank')
    expect(open.attributes('rel')).toContain('noopener')
  })

  it('copies the code and says so, or says the browser refused', async () => {
    serveOrder()
    const writeText = stubClipboard()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Copiar código').trigger('click')
    await settle()
    expect(writeText).toHaveBeenCalledWith('AA123456789BR')
    expect(say(wrapper)).toContain('Código copiado.')

    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    await button(wrapper, 'Copiar código').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Não foi possível copiar. Selecione o código e copie.')
    expect(say(wrapper)).not.toContain('Código copiado.')
  })

  it('has no site link for a carrier the store typed in', async () => {
    serveOrder(
      storeTracking({
        handover: 'delivery',
        shipments: [shipment({ carrier: 'other', carrierName: 'Rodonaves', serviceName: undefined, tracking: { carrier: 'other', carrierName: 'Rodonaves', trackingCode: 'RD998877' }, events: [] })],
      }),
    )
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Transportadora: Rodonaves')
    expect(say(wrapper)).toContain('Código de rastreio: RD998877')
    expect(wrapper.findAll('a').some((candidate) => candidate.text() === 'Abrir site da transportadora')).toBe(false)
  })

  it('says the label is prepared when there is no code yet', async () => {
    serveOrder(storeTracking({ handover: 'delivery', shipments: [shipment({ state: 'prepared', tracking: undefined, events: [] })] }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('A loja já preparou o envio. O código de rastreio aparece aqui quando o pacote for postado.')
    expect(say(wrapper)).not.toContain('Código de rastreio:')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Copiar código')).toBe(false)
  })

  it('words an undelivered package', async () => {
    serveOrder(storeTracking({ handover: 'delivery', shipments: [shipment({ state: 'undelivered', events: [{ kind: 'posted', at: '2026-12-05T17:35:00Z' }, { kind: 'undelivered', at: '2026-12-08T13:00:00Z' }] })] }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Não entregue em')
  })

  it('lists every package and names which code each button copies', async () => {
    serveOrder(
      storeTracking({
        handover: 'delivery',
        shipments: [shipment(), shipment({ tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'BB987654321BR', siteHasCode: false }, events: [] })],
      }),
    )
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(buttonNamed(wrapper, 'Copiar código AA123456789BR').exists()).toBe(true)
    expect(buttonNamed(wrapper, 'Copiar código BB987654321BR').exists()).toBe(true)
  })

  it('shows nothing of Envio for a pickup or a delivery not yet shipped', async () => {
    serveOrder(storeTracking({ handover: 'delivery' }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toContain('Transportadora')
    expect(wrapper.findAll('h2').some((heading) => heading.text() === 'Envio')).toBe(false)
  })

  it('never shows what a client may not see, even if an answer carried it', async () => {
    const leaky = storeTracking({ handover: 'delivery', shipments: [shipment()] })
    const shipmentWithInternals = { ...leaky.order.shipments?.[0], labelCost: money(2810), melhorEnvioId: 'ord-77', supplierCode: 'FORN123', originDocument: '123.456.789-09' }
    const orderWithInternals = { ...leaky.order, shipments: [shipmentWithInternals] }
    serveStore(server)
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json({ ...leaky, order: orderWithInternals })))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const text = say(wrapper)
    expect(text).not.toContain('R$ 28,10')
    expect(text).not.toContain('ord-77')
    expect(text).not.toContain('FORN123')
    expect(text).not.toContain('123.456.789-09')
    expect(text).not.toMatch(/Custo da etiqueta|Saldo|Melhor Envio/)
  })

  describe.each([
    ['Padrão', undefined],
    ['Custom', 'motos_cruiser_1'],
    ['Clássica', 'motos_cruiser_2'],
    ['Esportiva', 'motos_sport'],
  ] as const)('in the %s style', (_name, key) => {
    it('shows the Envio block, the carrier link and the frete through the shared frame', async () => {
      serveStore(server, { page: storePage({ presentationKey: key }) })
      server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(posted())))
      const { wrapper } = await openStore('/p/tok_abc123')
      await settle()

      expect(wrapper.get('.enc-store').attributes('data-presentation')).toBe(key)
      expect(say(wrapper)).toContain('Código de rastreio: AA123456789BR')
      expect(say(wrapper)).toContain('Frete R$ 35,90 (Correios SEDEX)')
      expect(link(wrapper, 'Abrir site da transportadora').exists()).toBe(true)
    })

    it('shows Calcular frete in Seu pedido and the options in Finalizar', async () => {
      saveCart()
      serveStore(server, { page: storePage({ presentationKey: key }), quote: priced, shipping: shippingQuote() })
      const { wrapper } = await openStore('/pedido')
      await waitFor(() => expect(say(wrapper)).toContain('Total'))

      await field(wrapper, 'CEP').setValue('69050000')
      await button(wrapper, 'Calcular').trigger('click')
      await waitFor(() => expect(say(wrapper)).toContain('Correios SEDEX'))
      expect(wrapper.get('.enc-store').attributes('data-presentation')).toBe(key)
    })
  })
})

describe('Envio in Minhas encomendas', () => {
  it('shows the same block as the order link', async () => {
    serveStore(server)
    serveSession(server, clientSessionOf())
    server.use(
      http.get('*/api/v1/me/orders/:id', () =>
        HttpResponse.json(
          storeTracking({
            handover: 'delivery',
            freight: money(3590),
            shipping: { name: 'Correios SEDEX', days: 2 },
            shipments: [shipment()],
          }),
        ),
      ),
    )
    const { wrapper } = await openStore(`/minhas-encomendas/${ids.kit2}`)
    await flushPromises()
    await settle()

    expect(say(wrapper)).toContain('Transportadora: Correios SEDEX')
    expect(say(wrapper)).toContain('Código de rastreio: AA123456789BR')
    expect(say(wrapper)).toContain('Frete R$ 35,90 (Correios SEDEX)')
    expect(link(wrapper, 'Abrir site da transportadora').exists()).toBe(true)
    expect(buttonNamed(wrapper, 'Copiar código').exists()).toBe(true)
  })
})

// Nothing of the store page or the client area reads the Dono's posting fee
// or "Ganho no frete" (ADR 0040, rule 7): no source outside the tests names them.
describe('the posting fee stays out of the store app', () => {
  it('is named by no source file', () => {
    const sources = import.meta.glob(['../../**/*.ts', '../../**/*.vue', '!../../**/*.test.ts'], { query: '?raw', import: 'default', eager: true })
    const files = Object.entries(sources)
    expect(files.length).toBeGreaterThan(20)
    const naming = files.filter(([, text]) => /PostingFee|postingFee|freightEarned/.test(String(text))).map(([path]) => path)
    expect(naming).toEqual([])
  })
})
