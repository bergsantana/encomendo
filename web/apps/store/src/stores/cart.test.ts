import type { StoreQuote } from '@encomendo/api'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { asOrder, ids, money, placedOrder, quoteOf } from '../testing/fixtures'
import { problem, type Seen } from '../testing/app'
import { quoteDelayMs, useCartStore } from './cart'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  vi.useRealTimers()
})
afterAll(() => server.close())
beforeEach(() => setActivePinia(createPinia()))

const mirror = { id: ids.item, name: 'Espelho retrovisor' }
const cape = { id: ids.itemWithOption, name: 'Capa de banco' }
const contact = { name: 'Ana Souza', phone: '5592991234567' }

/** serveQuotes answers every quote with `answer` and records the bodies. */
function serveQuotes(answer: (lines: number) => StoreQuote = () => quoteOf()): Seen[] {
  const seen: Seen[] = []
  server.use(
    http.post('*/api/v1/store/quote', async ({ request }) => {
      const body = (await request.json()) as { lines: unknown[] }
      seen.push({ url: new URL(request.url), body, key: null })
      return HttpResponse.json(answer(body.lines.length))
    }),
  )
  return seen
}

/** waitForQuote waits, with the fake timers running, until the cart is no longer asking. */
async function waitForQuote(): Promise<void> {
  await vi.advanceTimersByTimeAsync(quoteDelayMs)
  await vi.waitFor(() => expect(useCartStore().quoting).toBe(false))
}

describe('the quote', () => {
  it('asks once, 300 ms after the last change, with every line', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const seen = serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')

    cart.addItem(mirror)
    await vi.advanceTimersByTimeAsync(quoteDelayMs - 50)
    cart.addItem(cape, [{ itemId: cape.id, optionId: ids.option, choiceId: ids.red }])
    await vi.advanceTimersByTimeAsync(quoteDelayMs - 50)
    expect(seen).toHaveLength(0)
    expect(cart.quoting).toBe(true)

    await waitForQuote()

    expect(seen).toHaveLength(1)
    expect(seen[0]?.body).toEqual({
      lines: [
        { itemId: ids.item, quantity: 1 },
        { itemId: ids.itemWithOption, quantity: 1, options: [{ itemId: cape.id, optionId: ids.option, choiceId: ids.red }] },
      ],
      handover: 'pickup',
    })
    expect(cart.quote?.total).toEqual(money(8000))
  })

  it('asks again when the handover changes, because a delivery says the frete is to agree', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const seen = serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    await waitForQuote()

    cart.setHandover('delivery')
    await waitForQuote()

    expect(seen.map((call) => (call.body as { handover: string }).handover)).toEqual(['pickup', 'delivery'])
  })

  it('merges the same item into one line, and removes a line with its quantity at 0', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')

    cart.addItem(mirror)
    cart.addItem(mirror)
    expect(cart.lines).toEqual([{ itemId: ids.item, quantity: 2 }])
    cart.setItemQuantity(mirror, 0)
    expect(cart.empty).toBe(true)
    expect(cart.quote).toBeNull()
    await vi.advanceTimersByTimeAsync(quoteDelayMs * 2)
  })

  it('never takes more than 99 of an item', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')

    cart.setItemQuantity(mirror, 120)

    expect(cart.itemQuantity(ids.item)).toBe(99)
    await waitForQuote()
  })

  it('keeps the unavailable lines named by lines[i] when the store no longer offers them', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    server.use(http.post('*/api/v1/store/quote', () => problem(404, 'not_on_store', { errors: [{ field: 'lines[1]', message: 'Item indisponível.' }] })))
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    cart.addItem(cape, [{ itemId: cape.id, optionId: ids.option, choiceId: ids.red }])

    await waitForQuote()

    expect(cart.unavailable).toEqual([1])
    expect(cart.unavailableNames).toEqual(['Capa de banco'])
    expect(cart.quoteError).toBeNull()
  })

  it('says so, and can ask again, when the quote fails', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    server.use(http.post('*/api/v1/store/quote', () => problem(503, 'unavailable')))
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    await waitForQuote()
    expect(cart.quoteError).toBe('O servidor não respondeu. Tente de novo em instantes.')

    serveQuotes()
    await cart.retryQuote()
    expect(cart.quoteError).toBeNull()
    expect(cart.quote?.total).toEqual(money(8000))
  })

  it('drops the quote of a line removed at once, so the others keep their places', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    serveQuotes(() =>
      quoteOf({
        lines: [
          { price: money(8000), items: [{ name: 'Espelho retrovisor', quantity: 1, unitPrice: money(8000), options: [], readyNow: true }] },
          { price: money(12500), items: [{ name: 'Capa de banco', quantity: 1, unitPrice: money(12000), options: ['Cor da capa: Vermelha'], readyNow: false }] },
        ],
      }),
    )
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    cart.addItem(cape, [{ itemId: cape.id, optionId: ids.option, choiceId: ids.red }])
    await waitForQuote()
    expect(cart.itemReadyNow(ids.item)).toBe(true)

    cart.removeLine(0)

    expect(cart.quote?.lines).toHaveLength(1)
    expect(cart.quote?.lines[0]?.items[0]?.name).toBe('Capa de banco')
    await vi.advanceTimersByTimeAsync(quoteDelayMs)
  })
})

describe('the tab storage', () => {
  it('keeps the cart per store, in sessionStorage and never in localStorage', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    await waitForQuote()

    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:cart') ?? 'null').entries).toHaveLength(1)
    expect(localStorage.length).toBe(0)

    await cart.open('marcenaria')
    expect(cart.empty).toBe(true)
    await cart.open('altarpm')
    expect(cart.lines).toEqual([{ itemId: ids.item, quantity: 1 }])
    await vi.waitFor(() => expect(cart.quote).not.toBeNull())
  })

  it('says the price moved when a cart read back from the tab quotes differently', async () => {
    sessionStorage.setItem(
      'encomendo:store:altarpm:cart',
      JSON.stringify({ entries: [{ name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }], handover: 'pickup', seen: { totalCents: 7000, readyBy: '2026-12-12' } }),
    )
    serveQuotes()
    const cart = useCartStore()

    await cart.open('altarpm')

    expect(cart.changed).toBe(true)
    expect(cart.quote?.total).toEqual(money(8000))
  })

  it('does not say the price moved when it did not', async () => {
    sessionStorage.setItem(
      'encomendo:store:altarpm:cart',
      JSON.stringify({ entries: [{ name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }], handover: 'pickup', seen: { totalCents: 8000, readyBy: '2026-12-12' } }),
    )
    serveQuotes()
    const cart = useCartStore()

    await cart.open('altarpm')

    expect(cart.changed).toBe(false)
  })
})

describe('placing the order', () => {
  async function cartWithMirror() {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    serveQuotes()
    const cart = useCartStore()
    await cart.open('altarpm')
    cart.addItem(mirror)
    await waitForQuote()
    vi.useRealTimers()
    return cart
  }

  /** serveOrders answers each attempt with the next answer and records the bodies and keys. */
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

  it('sends what the client saw in `expected`, and keeps the confirmation and clears the cart', async () => {
    const cart = await cartWithMirror()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

    const placed = await cart.place({ contact: { ...contact, email: 'ana@example.com' } })

    expect(placed).toBe(true)
    expect(asOrder(seen[0]?.body)).toEqual({
      lines: [{ itemId: ids.item, quantity: 1 }],
      handover: 'pickup',
      contact: { ...contact, email: 'ana@example.com' },
      expected: { totalCents: 8000, readyBy: '2026-12-12' },
    })
    expect(cart.empty).toBe(true)
    expect(cart.confirmation?.placed.number).toBe('P-0231')
    expect(cart.confirmation?.email).toBe('ana@example.com')
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:confirmation') ?? 'null').placed.trackingUrl).toContain('/p/')
    expect(sessionStorage.getItem('encomendo:store:altarpm:cart')).toBeNull()
  })

  it('never sends the honeypot unless something is in it', async () => {
    const cart = await cartWithMirror()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

    await cart.place({ contact, website: '' })

    expect(seen[0]?.body).not.toHaveProperty('website')
  })

  it('sends the same Idempotency-Key on a retry of the same attempt, and a new one for a new action', async () => {
    const cart = await cartWithMirror()
    const seen = serveOrders(
      () => problem(503, 'unavailable'),
      () => HttpResponse.json(placedOrder({ replayed: true, trackingUrl: undefined }), { status: 201 }),
    )

    expect(await cart.place({ contact })).toBe(false)
    expect(cart.placeError).toBe('O servidor não respondeu. Tente de novo em instantes.')
    expect(await cart.place({ contact })).toBe(true)

    expect(seen).toHaveLength(2)
    expect(seen[0]?.key).toBeTruthy()
    expect(seen[1]?.key).toBe(seen[0]?.key)
    expect(cart.confirmation?.placed.replayed).toBe(true)
    expect(cart.confirmation?.placed.trackingUrl).toBeUndefined()
  })

  it('shows the new values when the quote changed, and sends again with a new key', async () => {
    const cart = await cartWithMirror()
    const seen = serveOrders(
      () => problem(409, 'store_quote_changed', { quote: quoteOf({ total: money(9000), deposit: money(4500), readyBy: '2026-12-14' }) }),
      () => HttpResponse.json(placedOrder(), { status: 201 }),
    )

    expect(await cart.place({ contact })).toBe(false)

    expect(cart.placeError).toBe('Algo mudou no seu pedido. Confira o resumo e envie de novo.')
    expect(cart.quote?.total).toEqual(money(9000))
    expect(cart.changed).toBe(true)
    expect(cart.empty).toBe(false)

    expect(await cart.place({ contact })).toBe(true)
    expect(asOrder(seen[1]?.body).expected).toEqual({ totalCents: 9000, readyBy: '2026-12-14' })
    expect(seen[1]?.key).not.toBe(seen[0]?.key)
  })

  it('maps not_on_store to the cart lines', async () => {
    const cart = await cartWithMirror()
    serveOrders(() => problem(404, 'not_on_store', { errors: [{ field: 'lines[0]', message: 'Item indisponível.' }] }))

    expect(await cart.place({ contact })).toBe(false)

    expect(cart.unavailable).toEqual([0])
    expect(cart.unavailableNames).toEqual(['Espelho retrovisor'])
  })

  it('puts the API field messages next to the fields', async () => {
    const cart = await cartWithMirror()
    serveOrders(() =>
      problem(400, 'invalid', {
        errors: [
          { field: 'contact.phone', message: 'Confira o número: use DDD e 8 ou 9 dígitos.' },
          { field: 'address.cep', message: 'Confira o CEP: use 8 dígitos.' },
        ],
      }),
    )

    await cart.place({ contact })

    expect(cart.fieldErrors).toEqual({ phone: 'Confira o número: use DDD e 8 ou 9 dígitos.', 'address.cep': 'Confira o CEP: use 8 dígitos.' })
    expect(cart.placeError).toBe('Confira os campos destacados.')
  })

  it('words the rate limit with the wait', async () => {
    const cart = await cartWithMirror()
    serveOrders(() => problem(429, 'rate_limited', {}, { 'Retry-After': '120' }))

    await cart.place({ contact })

    expect(cart.placeError).toBe('Muitos pedidos em pouco tempo. Tente de novo em 2 minutos ou fale com a loja.')
  })

  it('keeps the link of the first answer when a replay of the same order comes after it', async () => {
    const cart = await cartWithMirror()
    serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await cart.place({ contact, ...{} })
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    cart.addItem(mirror)
    await waitForQuote()
    vi.useRealTimers()
    serveOrders(() => HttpResponse.json(placedOrder({ replayed: true, trackingUrl: undefined }), { status: 201 }))

    await cart.place({ contact })

    expect(cart.confirmation?.placed.trackingUrl).toContain('/p/tok_abc123')
    expect(cart.confirmation?.placed.replayed).toBe(false)
  })
})
