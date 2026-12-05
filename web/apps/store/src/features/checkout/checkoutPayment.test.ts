import type { StoreCheckout, StoreQuote } from '@encomendo/api'
import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, field, link, openStore, placedOrderKept, problem, say, serveSession, serveStore, settle, signOutEverywhere, typeDocument } from '../../testing/app'
import { clientOrder, clientProfile, money, orderSummary, placedOrder, quoteOf, storePage, storePayment, storePix, storeTracking, ids } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { pollTiming } from '../payment/usePaymentPolling'

vi.mock('../../navigation', () => ({ leave: vi.fn(), openInNewTab: vi.fn(() => true) }))

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const normalTiming = { ...pollTiming }
beforeEach(() => {
  pollTiming.firstMs = 5
  pollTiming.factor = 1.2
  pollTiming.maxMs = 20
})
afterEach(() => Object.assign(pollTiming, normalTiming))

const mirrorEntry = { name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }

function saveCart(handover = 'pickup'): void {
  sessionStorage.setItem('encomendo:store:altarpm:cart', JSON.stringify({ entries: [mirrorEntry], handover, seen: null }))
}

/** inHours is an instant that far from now, as the server sends a deadline. */
function inHours(hours: number): string {
  return new Date(Date.now() + hours * 3_600_000).toISOString()
}

/** quoteWith is the quote of one R$ 80,00 item, with what a test is about. */
function quoteWith(overrides: Partial<StoreQuote> = {}): StoreQuote {
  return quoteOf({ minimum: money(500), ...overrides })
}

const lowQuote = quoteWith({
  lines: [{ price: money(300), items: [{ name: 'Adesivo', quantity: 1, unitPrice: money(300), options: [], readyNow: false }] }],
  total: money(300),
  deposit: money(150),
  belowMinimum: true,
  missingToMinimum: money(200),
})

describe('the minimum order (ADR 0046)', () => {
  it('says it on Seu pedido with what is missing, and keeps Continuar off', async () => {
    saveCart()
    serveStore(server, { quote: lowQuote })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.'))

    expect(button(wrapper, 'Continuar').attributes('disabled')).toBeDefined()
  })

  it('says it in the cart bar, and still lets the client open the order', async () => {
    saveCart()
    serveStore(server, { quote: lowQuote })
    const { wrapper } = await openStore('/monte')
    await waitFor(() => expect(say(wrapper.get('[aria-label="Resumo do pedido"]'))).toContain('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.'))

    expect(button(wrapper, 'Ver pedido').attributes('disabled')).toBeUndefined()
  })

  it('keeps "Fazer pedido" off on Finalizar, and sends nothing', async () => {
    saveCart()
    serveStore(server, { quote: lowQuote })
    let sent = 0
    server.use(
      http.post('*/api/v1/store/orders', () => {
        sent += 1
        return problem(500, 'internal')
      }),
    )
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('O pedido mínimo é R$ 5,00.'))

    expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeDefined()
    expect(sent).toBe(0)
  })

  it('shows the new quote when the server refuses with below_minimum, and nothing was placed', async () => {
    saveCart()
    // The page held a quote that reached the minimum; the server now prices the item lower.
    serveStore(server, { quote: quoteWith() })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))
    server.use(http.post('*/api/v1/store/orders', () => problem(400, 'below_minimum', { quote: lowQuote })))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.')
    expect(say(wrapper)).toContain('R$ 3,00')
    expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeDefined()
    expect(sessionStorage.getItem('encomendo:store:altarpm:confirmation')).toBeNull()
  })

  it('says only the minimum when the refusal carries no quote', async () => {
    saveCart()
    serveStore(server, { quote: quoteWith() })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))
    server.use(http.post('*/api/v1/store/orders', () => problem(400, 'below_minimum')))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    expect(wrapper.get('[role="alert"]').text()).toBe('O pedido mínimo não foi atingido.')
  })
})

describe('Fazer pedido e pagar', () => {
  const depositNow = quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } })
  const totalNow = quoteWith({ noDepositDue: true, deposit: money(0), depositPercent: 0, checkout: { kind: 'balance', amount: money(8000) } })

  async function openFinalizar(quote: StoreQuote, handover = 'pickup') {
    saveCart(handover)
    serveStore(server, { quote })
    const opened = await openStore('/finalizar')
    await waitFor(() => expect(say(opened.wrapper)).toContain('Pagar agora'))
    return opened
  }

  it('says what is paid now, the sinal with its percent, and that the date waits for the payment', async () => {
    const { wrapper } = await openFinalizar(depositNow)

    expect(say(wrapper)).toContain('TotalR$ 80,00')
    expect(say(wrapper)).toContain('Pagar agoraR$ 40,00')
    expect(say(wrapper)).toContain('Sinal (50%)')
    expect(say(wrapper)).toContain('Pagamento ao fazer o pedido, por Pix ou cartão.')
    expect(say(wrapper)).toContain('Se o pedido for pago hoje. A data é confirmada com o pagamento.')
    expect(say(wrapper)).not.toContain('Sinal para confirmar')
    expect(say(wrapper)).toContain('Para confirmar, pague o sinal de R$ 40,00 agora, por Pix ou cartão. Você tem 24 horas; sem o pagamento, o pedido é cancelado.')
    expect(button(wrapper, 'Fazer pedido e pagar').exists()).toBe(true)
  })

  it('says "Sinal mínimo" when the sinal was raised to the online minimum', async () => {
    const { wrapper } = await openFinalizar(quoteWith({ deposit: money(200), depositPercent: 5, checkout: { kind: 'deposit', amount: money(500), raised: true } }))

    expect(say(wrapper)).toContain('Pagar agoraR$ 5,00')
    expect(say(wrapper)).toContain('Sinal mínimo')
    expect(say(wrapper)).toContain('Para confirmar, pague o sinal de R$ 5,00 agora')
  })

  it('says the whole order is paid, frete included, and never "Sem sinal"', async () => {
    const { wrapper } = await openFinalizar(totalNow)

    expect(say(wrapper)).toContain('Pagar agoraR$ 80,00')
    expect(say(wrapper)).toContain('Pedido todo, com o frete')
    expect(say(wrapper)).toContain('Para confirmar, pague o pedido de R$ 80,00 agora')
    expect(say(wrapper)).not.toContain('Sem sinal: o pedido é confirmado ao ser feito.')
  })

  it('says "o pedido", not "o sinal", when the sinal takes the whole order (ADR 0048 choice D)', async () => {
    const { wrapper } = await openFinalizar(quoteWith({ total: money(800), deposit: money(400), checkout: { kind: 'deposit', amount: money(800), wholeOrder: true } }))

    expect(say(wrapper)).toContain('Pedido todo, com o frete')
    expect(say(wrapper)).toContain('Para confirmar, pague o pedido de R$ 8,00 agora')
    expect(say(wrapper)).not.toContain('pague o sinal')
  })

  it('on a delivery with the frete to agree, says it is paid later', async () => {
    const { wrapper } = await openFinalizar({ ...totalNow, freightToAgree: true }, 'delivery')

    expect(say(wrapper)).toContain('O frete é combinado com a loja e pago depois.')
  })

  it('keeps the old words when the quote has no checkout', async () => {
    saveCart()
    serveStore(server, { quote: quoteWith() })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))

    expect(say(wrapper)).not.toContain('Pagar agora')
    expect(button(wrapper, 'Fazer pedido e pagar').exists()).toBe(true)
  })

  it('sends what the client saw in expected.checkout, and goes straight to the payment step', async () => {
    const { wrapper, router } = await openFinalizar(depositNow)
    const bodies: unknown[] = []
    const checkout: StoreCheckout = { kind: 'deposit', amount: money(4000), expiresAt: inHours(24) }
    server.use(
      http.post('*/api/v1/store/orders', async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json(placedOrder({ checkout }), { status: 201 })
      }),
      http.get('*/api/v1/store/track/:token/payment', () => HttpResponse.json(storePayment())),
    )
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))
    await settle()

    expect((bodies[0] as { expected: unknown }).expected).toEqual({ totalCents: 8000, readyBy: '2026-12-12', checkout: true })
    expect(say(wrapper)).toContain('Pedido P-0231: falta pagar')
    expect(say(wrapper)).toContain('Guarde o link do seu pedido para acompanhar.')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('shows the new summary when the server decided otherwise since the quote (store_quote_changed)', async () => {
    const { wrapper } = await openFinalizar(depositNow)
    server.use(http.post('*/api/v1/store/orders', () => problem(409, 'store_quote_changed', { quote: quoteWith() })))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Algo mudou no seu pedido. Confira o resumo e envie de novo.')
    expect(say(wrapper)).not.toContain('Pagar agora')
    expect(button(wrapper, 'Fazer pedido e pagar').exists()).toBe(true)
  })
})

describe('a store that does not take orders (ADR 0048)', () => {
  const noOrders = storePage({ takesOrders: false })
  const sentence = 'Esta loja ainda não recebe pedidos pelo site.'
  const checkout: StoreCheckout = { kind: 'deposit', amount: money(4000), expiresAt: inHours(24) }

  async function fillFinalizar(wrapper: Awaited<ReturnType<typeof openStore>>['wrapper']): Promise<void> {
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')
  }

  it('says so under the header on the store page, with "Falar com a loja", and keeps the catalog', async () => {
    serveStore(server, { page: noOrders })
    const { wrapper } = await openStore('/')

    expect(say(wrapper)).toContain(sentence)
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
    expect(say(wrapper)).toContain('Kits prontos')
  })

  it('shows no "Falar com a loja" in the notice when the store has no WhatsApp', async () => {
    serveStore(server, { page: storePage({ takesOrders: false, whatsappUrl: undefined }) })
    const { wrapper } = await openStore('/')

    expect(say(wrapper)).toContain(sentence)
    expect(wrapper.find('.not-taking a').exists()).toBe(false)
  })

  it('says nothing while the store takes orders', async () => {
    serveStore(server)
    const { wrapper } = await openStore('/')

    expect(say(wrapper)).not.toContain(sentence)
  })

  it('says nothing on tracking, which keeps working for orders already made', async () => {
    serveStore(server, { page: noOrders })
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(storeTracking())))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toContain(sentence)
    expect(say(wrapper)).toContain('Pedido P-0231')
  })

  it('puts the sentence above "Fazer pedido e pagar", which is off, and sends nothing, while the fields can still be filled', async () => {
    saveCart()
    serveStore(server, { page: noOrders, quote: quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } }) })
    let sent = 0
    server.use(
      http.post('*/api/v1/store/orders', () => {
        sent += 1
        return problem(500, 'internal')
      }),
    )
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Pagar agora'))
    await fillFinalizar(wrapper)

    expect(say(wrapper.get('form'))).toContain(sentence)
    expect(say(wrapper)).not.toContain('Para confirmar, pague')
    expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeDefined()
    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()
    expect(sent).toBe(0)
  })

  it('on 409 store_not_taking_orders says the sentence, turns the button off and saves nothing', async () => {
    saveCart()
    serveStore(server, { quote: quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } }) })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Pagar agora'))
    expect(say(wrapper)).not.toContain(sentence)
    server.use(http.post('*/api/v1/store/orders', () => problem(409, 'store_not_taking_orders', { title: sentence })))
    await fillFinalizar(wrapper)

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    expect(wrapper.get('form [role="alert"]').text()).toBe(sentence)
    expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeDefined()
    expect(wrapper.text()).not.toContain('Algo mudou no seu pedido')
    expect(sessionStorage.getItem('encomendo:store:altarpm:confirmation')).toBeNull()
    // The notice under the header says it too, now that the page knows.
    expect(wrapper.findAll('.not-taking')).toHaveLength(1)
  })

  it('keeps placing orders when the page does not say (takesOrders absent), leaving the decision to the server', async () => {
    saveCart()
    serveStore(server, { page: storePage({ takesOrders: undefined }), quote: quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } }) })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Pagar agora'))

    expect(button(wrapper, 'Fazer pedido e pagar').attributes('disabled')).toBeUndefined()
  })

  it('shows the amounts and "Falar com a loja" on Pedido feito for an order already made, with no payment block', async () => {
    serveStore(server, { page: noOrders })
    placedOrderKept(placedOrder({ checkout }))
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(404, 'store_not_found')))
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).not.toContain(sentence)
    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(say(wrapper)).not.toMatch(/Chave PIX|Combine o pagamento|Não foi possível abrir o pagamento/)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    // The header has its own "Falar com a loja": the one under the order is the page's, so look in `main`.
    const talk = wrapper.get('main').findAll('a').filter((a) => a.text() === 'Falar com a loja')
    expect(talk).toHaveLength(1)
    expect(talk[0]?.attributes('href')).toContain('https://wa.me/')
  })

  it('says the payment could not be opened, with "Tentar de novo", only when reading it failed', async () => {
    serveStore(server, { page: noOrders })
    placedOrderKept(placedOrder({ checkout }))
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(503, 'unavailable')))
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(wrapper.get('[role="alert"]').text()).toBe('Não foi possível abrir o pagamento agora. Tente de novo em instantes.')
    expect(button(wrapper, 'Tentar de novo').exists()).toBe(true)
    expect(wrapper.get('main').findAll('a').some((a) => a.text() === 'Falar com a loja')).toBe(false)
  })

  it('names the sentence as the description of the off button, and moves the focus to it after the 409', async () => {
    saveCart()
    serveStore(server, { quote: quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } }) })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Pagar agora'))
    expect(button(wrapper, 'Fazer pedido e pagar').attributes('aria-describedby')).toBeUndefined()
    server.use(http.post('*/api/v1/store/orders', () => problem(409, 'store_not_taking_orders', { title: sentence })))
    await fillFinalizar(wrapper)

    await button(wrapper, 'Fazer pedido e pagar').trigger('click')
    await settle()

    const alert = wrapper.get('form [role="alert"]')
    expect(alert.attributes('tabindex')).toBe('-1')
    expect(document.activeElement).toBe(alert.element)
    const describedBy = button(wrapper, 'Fazer pedido e pagar').attributes('aria-describedby')
    expect(describedBy).toBe(alert.attributes('id'))
  })

  it('describes the off button by the sentence when the page already says the store takes no orders', async () => {
    saveCart()
    serveStore(server, { page: noOrders, quote: quoteWith({ checkout: { kind: 'deposit', amount: money(4000) } }) })
    const { wrapper } = await openStore('/finalizar')
    await waitFor(() => expect(say(wrapper)).toContain('Pagar agora'))

    const id = button(wrapper, 'Fazer pedido e pagar').attributes('aria-describedby')
    expect(id).toBeTruthy()
    expect(wrapper.get(`#${id}`).text()).toBe(sentence)
  })
})

describe('Pedido feito, waiting for the payment', () => {
  // The page and the catalog first: a test's own payment routes are added after, so they win over the "online payments off" default.
  beforeEach(() => {
    serveStore(server)
  })

  function serveBlock(due: { kind: 'deposit' | 'balance' } = { kind: 'balance' }, amount = 8000) {
    server.use(
      http.get('*/api/v1/store/track/:token/payment', () => HttpResponse.json(storePayment({ due: { kind: due.kind, amount: money(amount) } }))),
      http.post('*/api/v1/store/track/:token/payment/check', () => HttpResponse.json({ recorded: false, seen: false, throttled: false })),
    )
  }

  async function openPlaced(checkout: StoreCheckout, overrides = {}) {
    placedOrderKept(placedOrder({ noDepositDue: true, deposit: money(0), checkout, ...overrides }), { name: 'Ana Souza', orderDocument: true })
    const opened = await openStore('/pedido-feito')
    await settle()
    return opened
  }

  it('asks the whole order with the deadline, opens on Pix or card, and never offers to pay later or shows a PIX key', async () => {
    serveBlock()
    const { wrapper } = await openPlaced({ kind: 'balance', amount: money(8000), expiresAt: inHours(24) })

    expect(say(wrapper)).toContain('Pedido P-0231: falta pagar')
    expect(say(wrapper)).toMatch(/Pague até \S+, \d{2}:\d{2} para confirmar o pedido\./)
    expect(say(wrapper)).toContain('Total do pedido: R$ 80,00')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
    expect(button(wrapper, 'Pagar com cartão').exists()).toBe(true)
    expect(say(wrapper)).not.toContain('Pagar depois, direto com a loja')
    expect(say(wrapper)).not.toContain('Pagar o pedido agora')
    expect(say(wrapper)).not.toContain('Chave PIX')
    expect(say(wrapper)).not.toContain('Pedido confirmado!')
    expect(say(wrapper)).toContain('Pronto até')
    expect(say(wrapper)).toContain('se for pago hoje.')
  })

  it('asks the sinal when one is due', async () => {
    serveBlock({ kind: 'deposit' }, 4000)
    const { wrapper } = await openPlaced({ kind: 'deposit', amount: money(4000), expiresAt: inHours(24) })

    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('never says a Pix code lasts past the order', async () => {
    const deadline = new Date(Date.now() + 3_600_000)
    const hour = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit' }).format(deadline)
    serveBlock()
    // Asaas would keep the code for a day; the order's deadline is in an hour.
    server.use(http.post('*/api/v1/store/track/:token/payment/pix', () => HttpResponse.json(storePix({ amount: money(8000), expiresAt: inHours(24) }))))
    const { wrapper } = await openPlaced({ kind: 'balance', amount: money(8000), expiresAt: deadline.toISOString() })

    await button(wrapper, 'Pagar com Pix').trigger('click')
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(say(wrapper)).toContain(`Este código vale até ${hour}.`)
  })

  it('says "Pagamento recebido!", "Pedido confirmado." and shows the steps once the payment is seen', async () => {
    let recorded = false
    server.use(
      http.get('*/api/v1/store/track/:token/payment', () => HttpResponse.json(recorded ? storePayment({ due: null }) : storePayment({ due: { kind: 'balance', amount: money(8000) } }))),
      http.post('*/api/v1/store/track/:token/payment/pix', () => HttpResponse.json(storePix({ amount: money(8000) }))),
      http.post('*/api/v1/store/track/:token/payment/check', () => {
        recorded = true
        return HttpResponse.json({ recorded: true, seen: true, throttled: false })
      }),
      http.get('*/api/v1/store/track/:token', () => HttpResponse.json(storeTracking({ deliveryDate: '2026-12-18', steps: [{ label: 'Na fila', state: 'current' }, { label: 'Pronto', state: 'upcoming' }] }))),
    )
    const { wrapper } = await openPlaced({ kind: 'balance', amount: money(8000), expiresAt: inHours(24) })

    await button(wrapper, 'Pagar com Pix').trigger('click')
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Pagamento recebido!'))
    await waitFor(() => expect(say(wrapper)).toContain('Pedido confirmado.'))

    expect(say(wrapper)).toContain('Pronto até')
    expect(say(wrapper)).not.toContain('se for pago hoje')
    await waitFor(() => expect(say(wrapper)).toContain('Na fila'))
    // The date is the one the paid order has now, not the one of the placing.
    expect(say(wrapper)).toContain('Pronto até sex., 18/12/2026.')
    expect(say(wrapper)).not.toContain('Pague até')
  })

  it('says the payment could not be opened, with a way to try again', async () => {
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(503, 'provider_unavailable')))
    const { wrapper } = await openPlaced({ kind: 'balance', amount: money(8000), expiresAt: inHours(24) })

    expect(say(wrapper)).toContain('Não foi possível abrir o pagamento agora. Tente de novo em instantes.')
    expect(say(wrapper)).not.toContain('Chave PIX')
    expect(button(wrapper, 'Tentar de novo').exists()).toBe(true)
  })

  it('on a replay with no link, names the deadline and asks the store for the link', async () => {
    placedOrderKept(placedOrder({ trackingUrl: undefined, replayed: true, checkout: { kind: 'balance', amount: money(8000), expiresAt: inHours(24) } }))
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Seu pedido P-0231 já foi feito. Peça o link do pedido à loja pelo WhatsApp.')
    expect(say(wrapper)).toMatch(/Pague até \S+, \d{2}:\d{2} para confirmar o pedido\./)
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })
})

describe('Acompanhar pedido, awaiting and expired', () => {
  const awaitingOrder = (steps: { label: string; state: 'done' | 'current' | 'upcoming' }[]) => ({
    awaitingDeposit: false,
    deliveryDate: undefined,
    paid: money(0),
    balanceDue: money(8000),
    depositDue: money(0),
    steps,
    items: [{ name: 'Espelho retrovisor', quantity: 1, options: [] }],
    checkout: { state: 'awaiting' as const, kind: 'balance' as const, amount: money(8000), expiresAt: inHours(20) },
  })

  function serveTracking(tracking: ReturnType<typeof storeTracking>) {
    serveStore(server)
    server.use(
      http.get('*/api/v1/store/track/:token', () => HttpResponse.json(tracking)),
      http.get('*/api/v1/store/track/:token/payment', () => HttpResponse.json(storePayment({ due: { kind: 'balance', amount: money(8000) } }))),
    )
  }

  it.each([
    ['a repair list', [{ label: 'Pedido recebido', state: 'current' as const }, { label: 'Em produção', state: 'upcoming' as const }]],
    ['an installation list', [{ label: 'Orçamento aprovado', state: 'current' as const }, { label: 'Instalação marcada', state: 'upcoming' as const }]],
  ])('shows "Aguardando pagamento" in place of the steps and the date, with %s', async (_name, steps) => {
    serveTracking(storeTracking(awaitingOrder(steps)))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Aguardando pagamento')
    expect(say(wrapper)).toMatch(/Pague até \S+, \d{2}:\d{2} para confirmar o pedido\. Sem o pagamento, o pedido é cancelado\./)
    expect(say(wrapper)).toContain('Total do pedido: R$ 80,00')
    for (const step of steps) expect(say(wrapper)).not.toContain(step.label)
    expect(say(wrapper)).not.toContain('Etapas')
    expect(say(wrapper)).not.toContain('Entrega prevista')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
    expect(say(wrapper)).not.toContain('Pagar depois, direto com a loja')
  })

  it('shows no word on the items and no PIX key', async () => {
    serveTracking(storeTracking(awaitingOrder([{ label: 'Pedido recebido', state: 'current' }])))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('1× Espelho retrovisor')
    expect(say(wrapper)).not.toContain('Chave PIX')
    expect(say(wrapper)).not.toContain('Pague o sinal para confirmar')
  })

  it('shows the usual view once it is paid: the checkout is gone', async () => {
    serveTracking(storeTracking({ steps: [{ label: 'Na fila', state: 'current' }] }))
    server.use(http.get('*/api/v1/store/track/:token/payment', () => HttpResponse.json(storePayment({ due: null }))))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toContain('Aguardando pagamento')
    expect(say(wrapper)).toContain('Na fila')
    expect(say(wrapper)).toContain('Entrega prevista')
  })

  const expiredOrder = (latePayment?: 'refunding' | 'refunded' | 'store_refunds') =>
    storeTracking({
      cancelled: true,
      awaitingDeposit: false,
      deliveryDate: undefined,
      steps: [{ label: 'Cancelado', state: 'current' }],
      checkout: { state: 'expired', kind: 'balance', amount: money(8000), expiresAt: inHours(-2), ...(latePayment === undefined ? {} : { latePayment }) },
    })

  it('says it was cancelled for lack of payment, with "Voltar à loja" and "Falar com a loja", and no payment step', async () => {
    serveTracking(expiredOrder())
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Cancelado')
    expect(say(wrapper)).toContain('O pagamento não foi feito em 24 horas, e o pedido foi cancelado. Para comprar, faça um novo pedido.')
    expect(say(wrapper)).not.toContain('Recebemos o seu pagamento')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Pagar com Pix')).toBe(false)
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
    await link(wrapper, 'Voltar à loja').trigger('click')
    await settle()
    expect(router.currentRoute.value.name).toBe('home')
  })

  it.each([
    ['refunding', 'Recebemos o seu pagamento depois do cancelamento. Ele está sendo devolvido.'],
    ['refunded', 'Pagamento devolvido. O valor volta pela mesma forma de pagamento.'],
    ['store_refunds', 'Recebemos o seu pagamento depois do cancelamento. A loja vai devolver o valor.'],
  ] as const)('says what became of a payment that came after the cancel: %s', async (state, words) => {
    serveTracking(expiredOrder(state))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain(words)
    // Nothing internal reaches the client: no fee, no account.
    expect(say(wrapper)).not.toMatch(/Taxa|Asaas/)
  })
})

describe('Minhas encomendas, awaiting', () => {
  it('shows "Aguardando pagamento" in place of the step and the date on the card', async () => {
    serveStore(server)
    serveSession(server)
    server.use(
      http.get('*/api/v1/me/orders', () => HttpResponse.json({ items: [orderSummary({ step: 'Pedido recebido', awaitingPayment: true, deliveryDate: undefined, balanceDue: money(8000) })] })),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    const card = say(wrapper.get('a.card'))
    expect(card).toContain('Aguardando pagamento')
    expect(card).not.toContain('Pedido recebido')
    expect(card).not.toContain('Entrega prevista')
  })

  it('opens it with the deadline and the line to pay on the store link', async () => {
    serveStore(server)
    serveSession(server, { accessToken: 'a', accessExpiresAt: '2030-01-01T00:00:00Z', account: clientProfile() })
    server.use(
      http.get('*/api/v1/me/orders', () => HttpResponse.json({ items: [orderSummary({ awaitingPayment: true, deliveryDate: undefined })] })),
      http.get('*/api/v1/me/orders/:id', () =>
        HttpResponse.json(
          storeTracking(
            { ...clientOrder(), awaitingDeposit: false, deliveryDate: undefined, checkout: { state: 'awaiting', kind: 'deposit', amount: money(4000), expiresAt: inHours(10) } },
            { payViaLink: true },
          ),
        ),
      ),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()
    await wrapper.get('a.card').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Aguardando pagamento')
    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(say(wrapper)).toContain('Pague pelo link do pedido que a loja enviou.')
    expect(say(wrapper)).not.toContain('Etapas')
  })
})
