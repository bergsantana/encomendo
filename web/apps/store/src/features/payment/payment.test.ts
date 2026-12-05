import type { StorePayment, StorePix } from '@encomendo/api'
import { enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { leave, openInNewTab } from '../../navigation'
import { button, field, link, openStore, placedOrderKept, problem, say, serveStore, settle, signOutEverywhere } from '../../testing/app'
import { money, placedOrder, storeCard, storePayment, storePix, storeTracking } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { pollTiming } from './usePaymentPolling'

vi.mock('../../navigation', () => ({ leave: vi.fn(), openInNewTab: vi.fn(() => true) }))

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  localStorage.clear()
  signOutEverywhere()
  vi.mocked(leave).mockClear()
  vi.mocked(openInNewTab).mockClear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const normalTiming = { ...pollTiming }
beforeEach(() => {
  // Polls a few milliseconds apart, so a test needs no fake clock.
  pollTiming.firstMs = 5
  pollTiming.factor = 1.2
  pollTiming.maxMs = 20
})
afterEach(() => Object.assign(pollTiming, normalTiming))

const cpfTyped = '529.982.247-25'
const cpfDigits = '52998224725'

interface Calls {
  pix: unknown[]
  card: unknown[]
  checks: number
  payments: number
  tracking: number
}

interface Serving {
  payment?: StorePayment | (() => StorePayment)
  pix?: StorePix | (() => Response)
  card?: Response
  check?: (call: number) => Response
  tracking?: ReturnType<typeof storeTracking> | (() => ReturnType<typeof storeTracking>)
}

/** serveOrder answers an order by its token and the whole payment block, and counts what the page asked. */
function serveOrder(serving: Serving = {}): Calls {
  const calls: Calls = { pix: [], card: [], checks: 0, payments: 0, tracking: 0 }
  serveStore(server)
  const tracking = serving.tracking ?? storeTracking({ awaitingDeposit: true, deliveryDate: undefined, paid: money(0), balanceDue: money(8000), depositDue: money(4000) })
  server.use(
    http.get('*/api/v1/store/track/:token', () => {
      calls.tracking += 1
      return HttpResponse.json(typeof tracking === 'function' ? tracking() : tracking)
    }),
    http.get('*/api/v1/store/track/:token/payment', () => {
      calls.payments += 1
      const block = serving.payment ?? storePayment()
      return HttpResponse.json(typeof block === 'function' ? block() : block)
    }),
    http.post('*/api/v1/store/track/:token/payment/pix', async ({ request }) => {
      calls.pix.push(await request.json())
      const answer = serving.pix ?? storePix()
      return typeof answer === 'function' ? answer() : HttpResponse.json(answer)
    }),
    http.post('*/api/v1/store/track/:token/payment/card', async ({ request }) => {
      calls.card.push(await request.json())
      return serving.card ?? HttpResponse.json(storeCard())
    }),
    http.post('*/api/v1/store/track/:token/payment/check', () => {
      calls.checks += 1
      return serving.check?.(calls.checks) ?? HttpResponse.json({ recorded: false, seen: false, throttled: false })
    }),
  )
  return calls
}

async function fillPayer(wrapper: VueWrapper, name = 'Ana Souza', cpf = cpfDigits): Promise<void> {
  await field(wrapper, 'Nome de quem paga').setValue(name)
  await field(wrapper, 'CPF de quem paga').setValue(cpf)
}

/** payWithPix chooses Pix, fills the payer and asks for the code. */
async function payWithPix(wrapper: VueWrapper): Promise<void> {
  await button(wrapper, 'Pagar com Pix').trigger('click')
  await fillPayer(wrapper)
  await button(wrapper, 'Pagar com Pix').trigger('click')
  await settle()
}

const anotherTracking = (overrides = {}) =>
  storeTracking({ awaitingDeposit: true, deliveryDate: undefined, paid: money(0), balanceDue: money(8000), depositDue: money(4000), ...overrides })

describe('using the order\'s own CPF or CNPJ (ADR 0042)', () => {
  const withDocument = () => storeTracking({ awaitingDeposit: true, deliveryDate: undefined, paid: money(0), balanceDue: money(8000), depositDue: money(4000) }, { orderDocument: true })
  const useDocument = 'Usar o CPF/CNPJ informado no pedido'

  it('offers the choice checked, hides the CPF field and sends useOrderDocument for Pix', async () => {
    const calls = serveOrder({ tracking: withDocument })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com Pix').trigger('click')

    expect((field(wrapper, useDocument).element as HTMLInputElement).checked).toBe(true)
    expect(wrapper.findAll('label').some((label) => label.text() === 'CPF de quem paga')).toBe(false)
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(calls.pix).toEqual([{ name: 'Ana Souza', useOrderDocument: true }])
  })

  it('sends it for a card too, with the installments', async () => {
    const calls = serveOrder({ tracking: withDocument })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Continuar para o pagamento').trigger('click')
    await settle()

    expect(calls.card).toEqual([{ name: 'Ana Souza', useOrderDocument: true, installments: 1 }])
  })

  it('brings the CPF field back when it is unchecked, and then works as before', async () => {
    const calls = serveOrder({ tracking: withDocument })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await button(wrapper, 'Pagar com Pix').trigger('click')

    await field(wrapper, useDocument).setValue(false)
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Confira o CPF.')
    expect(calls.pix).toHaveLength(0)

    await fillPayer(wrapper)
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(calls.pix).toEqual([{ name: 'Ana Souza', cpf: cpfDigits, useOrderDocument: false }])
  })

  it('asks for the CPF when the server finds no document on the order after all', async () => {
    serveOrder({ tracking: withDocument, pix: () => problem(400, 'invalid', { errors: [{ field: 'useOrderDocument', message: 'Este pedido não tem documento.' }] }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Informe o CPF de quem paga.')
    expect(wrapper.findAll('label').some((label) => label.text() === 'CPF de quem paga')).toBe(true)
  })

  it('offers nothing when the order keeps no document', async () => {
    serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await button(wrapper, 'Pagar com Pix').trigger('click')

    expect(say(wrapper)).not.toContain(useDocument)
    expect(wrapper.findAll('label').some((label) => label.text() === 'CPF de quem paga')).toBe(true)
  })
})

describe('the payment block of Acompanhar pedido', () => {
  it('asks to pay the sinal with Pix or card, and not the PIX key, when the account is approved', async () => {
    serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const text = say(wrapper)
    expect(text).toContain('Pague o sinal para confirmar')
    expect(text).toContain('R$ 40,00')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
    expect(button(wrapper, 'Pagar com cartão').exists()).toBe(true)
    expect(text).not.toContain('Chave PIX')
    expect(text).not.toContain('Combine o pagamento do sinal com a loja.')
  })

  it('shows the amounts and "Falar com a loja", never a PIX key, when online payment is off', async () => {
    serveOrder({ tracking: anotherTracking() })
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(404, 'store_not_found')))
    const withKey = storeTracking(
      { awaitingDeposit: true, deliveryDate: undefined, paid: money(0), balanceDue: money(8000), depositDue: money(4000) },
      { pix: { kind: 'random', key: 'chave-aleatoria-123', receiver: 'Alta RPM Ltda' } },
    )
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(withKey)))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    // The PIX key still travels in the answer until the backend drops it (ADR 0048): the page never draws it.
    expect(say(wrapper)).not.toMatch(/Chave PIX|chave-aleatoria-123|Alta RPM Ltda|Combine o pagamento|Pagar com Pix/)
    expect(say(wrapper)).toMatch(/Falta\s*R\$ 80,00/)
    // An order made before ADR 0048 still says what its sinal is, from the API's depositDue.
    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
  })

  it('shows the amounts and no buttons for a sinal below Asaas\'s minimum on an approved store', async () => {
    serveOrder({ payment: storePayment({ enabled: false, belowMinimum: true, installments: [] }) })
    const belowMinimum = storeTracking(
      { awaitingDeposit: true, deliveryDate: undefined, paid: money(0), balanceDue: money(800), depositDue: money(300) },
      { pix: { kind: 'random', key: 'chave-aleatoria-123', receiver: 'Alta RPM Ltda' } },
    )
    server.use(http.get('*/api/v1/store/track/:token', () => HttpResponse.json(belowMinimum)))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toMatch(/Chave PIX|chave-aleatoria-123|Combine o pagamento/)
    expect(say(wrapper)).toMatch(/Falta\s*R\$ 8,00/)
    expect(say(wrapper)).toContain('Sinal: R$ 3,00')
    expect(say(wrapper)).not.toContain('Pagar com Pix')
    expect(say(wrapper)).not.toContain('Pagar com cartão')
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
  })

  it('shows the amounts and "Falar com a loja" when the server answers 404 for the payment block', async () => {
    serveOrder()
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(404, 'not_found')))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toContain('Combine o pagamento do sinal com a loja.')
    expect(say(wrapper)).not.toContain('Pagar com Pix')
    expect(say(wrapper)).toMatch(/Falta\s*R\$ 80,00/)
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('shows no "Sinal:" line while the online block is open, nor once the sinal is paid', async () => {
    serveOrder()
    const open = await openStore('/p/tok_abc123')
    await settle()
    expect(say(open.wrapper)).toContain('Pague o sinal para confirmar')
    expect(say(open.wrapper)).not.toContain('Sinal: R$')
    open.wrapper.unmount()

    serveOrder({ tracking: anotherTracking({ awaitingDeposit: false, deliveryDate: '2026-12-12', depositDue: money(0), paid: money(4000), balanceDue: money(4000) }) })
    server.use(http.get('*/api/v1/store/track/:token/payment', () => problem(404, 'not_found')))
    const paid = await openStore('/p/tok_abc123')
    await settle()
    expect(say(paid.wrapper)).not.toContain('Sinal: R$')
  })

  it('says the store asked for a payment, with the day it is good until', async () => {
    serveOrder({
      tracking: anotherTracking({ awaitingDeposit: false, deliveryDate: '2026-12-12', depositDue: money(0), paid: money(4000), balanceDue: money(4000) }),
      payment: storePayment({ due: { kind: 'balance', amount: money(4000), chargeId: storePix().chargeId, expiresAt: '2026-12-05T15:00:00Z' } }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('A loja pediu o pagamento do saldo: R$ 40,00')
    expect(say(wrapper)).toMatch(/Vale até \p{L}+\.?, 0[45]\/12\/2026\./u)
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('sends the store Cobrança with the payment and names a sinal Cobrança "sinal"', async () => {
    const chargeId = storePix().chargeId
    const calls = serveOrder({ payment: storePayment({ due: { kind: 'deposit', amount: money(4000), chargeId, expiresAt: '2026-12-05T15:00:00Z' } }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    expect(say(wrapper)).toContain('A loja pediu o pagamento do sinal: R$ 40,00')

    await payWithPix(wrapper)
    expect(calls.pix).toEqual([{ name: 'Ana Souza', cpf: cpfDigits, useOrderDocument: false, chargeId }])
  })

  it('offers "Pagar o pedido agora" for an order placed before ADR 0048 when nothing is awaited, and never "Pagar depois, direto com a loja"', async () => {
    serveOrder({
      tracking: anotherTracking({ awaitingDeposit: false, deliveryDate: '2026-12-12', depositDue: money(0), paid: money(0), balanceDue: money(8000) }),
      payment: storePayment({ due: { kind: 'balance', amount: money(8000) } }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Pedido confirmado!')
    expect(say(wrapper)).toContain('R$ 80,00')
    expect(say(wrapper)).not.toContain('Pagar depois')
    expect(() => button(wrapper, 'Pagar com Pix')).toThrow()

    await button(wrapper, 'Pagar o pedido agora').trigger('click')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)

    wrapper.unmount()
  })

  it('shows no payment block for a cancelled order', async () => {
    const calls = serveOrder({ tracking: storeTracking({ cancelled: true, steps: [{ label: 'Cancelado', state: 'current' }], items: [] }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).not.toContain('Pagar com Pix')
    expect(calls.payments).toBe(0)
  })
})

describe('the payer step', () => {
  it('asks for the name and the CPF first, with the CPF hint, and masks the CPF as it is typed', async () => {
    serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com Pix').trigger('click')

    expect(say(wrapper)).toContain('O CPF vai só para o Asaas, para gerar o pagamento. O Encomendo não guarda.')
    await field(wrapper, 'CPF de quem paga').setValue('52998224725')
    expect((field(wrapper, 'CPF de quem paga').element as HTMLInputElement).value).toBe(cpfTyped)
  })

  it('names the fields to fix and sends nothing', async () => {
    const calls = serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com Pix').trigger('click')
    await fillPayer(wrapper, '', '123')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Informe o nome de quem paga.')
    expect(say(wrapper)).toContain('Confira o CPF.')
    expect(calls.pix).toHaveLength(0)
  })

  it('goes back to the choice with "Voltar"', async () => {
    serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')
    await button(wrapper, 'Voltar').trigger('click')

    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('fills "Nome de quem paga" with the name typed on Finalizar', async () => {
    placedOrderKept(placedOrder(), { name: 'Ana Souza' })
    serveOrder()
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    await button(wrapper, 'Pagar com Pix').trigger('click')

    expect((field(wrapper, 'Nome de quem paga').element as HTMLInputElement).value).toBe('Ana Souza')
  })
})

describe('paying with Pix', () => {
  it('shows the QR code, copies the code, says when it stops working and waits', async () => {
    const calls = serveOrder({ pix: storePix({ expiresAt: '2030-01-01T15:30:00Z' }) })
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)

    expect(calls.pix).toEqual([{ name: 'Ana Souza', cpf: cpfDigits, useOrderDocument: false }])
    expect(wrapper.get('img[alt="QR Code do Pix"]').attributes('src')).toMatch(/^data:image\/png;base64,/)
    expect(say(wrapper)).toMatch(/Este código vale até \d{2}:30\./)
    expect(say(wrapper)).toContain('Esperando o pagamento…')
    // A live region, so a screen reader hears the wait and its end.
    expect(wrapper.findAll('[role="status"]').map((region) => region.text())).toContain('Esperando o pagamento…')

    await button(wrapper, 'Copiar código Pix').trigger('click')
    await settle()
    expect(writeText).toHaveBeenCalledWith(storePix().payload)
    expect(say(wrapper)).toContain('Código copiado.')
  })

  it('shows the code when the browser refuses to copy it', async () => {
    serveOrder()
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await payWithPix(wrapper)

    await button(wrapper, 'Copiar código Pix').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Não foi possível copiar. Selecione o texto e copie.')
    expect(say(wrapper)).toContain(storePix().payload)
  })

  it('asks politely until the payment is on the order, then says so and reads the order again', async () => {
    let paid = false
    const calls = serveOrder({
      check: (call) => {
        paid = call >= 3
        return HttpResponse.json({ recorded: paid, seen: false, throttled: false })
      },
      payment: () => (paid ? storePayment({ enabled: false, due: null, installments: [] }) : storePayment()),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    const readsBefore = calls.tracking

    await payWithPix(wrapper)
    await waitFor(() => expect(say(wrapper)).toContain('Sinal recebido!'))

    expect(calls.checks).toBe(3)
    expect(say(wrapper)).not.toContain('Esperando o pagamento…')
    expect(wrapper.get('[role="status"]').text()).toBe('Sinal recebido!')
    await waitFor(() => expect(calls.tracking).toBe(readsBefore + 1))
    expect(document.activeElement?.textContent).toBe('Sinal recebido!')
    // Done: it asks no more.
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(calls.checks).toBe(3)
  })

  it('says "Pagamento recebido!" when what was paid is not the sinal', async () => {
    let paid = false
    serveOrder({
      tracking: anotherTracking({ awaitingDeposit: false, deliveryDate: '2026-12-12', depositDue: money(0), paid: money(4000), balanceDue: money(4000) }),
      payment: () => (paid ? storePayment({ enabled: false, due: null, installments: [] }) : storePayment({ due: { kind: 'balance', amount: money(4000), chargeId: storePix().chargeId } })),
      check: () => {
        paid = true
        return HttpResponse.json({ recorded: true, seen: true, throttled: false })
      },
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)
    await waitFor(() => expect(say(wrapper)).toContain('Pagamento recebido!'))
  })

  it('shows "Pedido feito" paid: the confirmation says "Sinal recebido!" in place of the sinal block', async () => {
    let paid = false
    placedOrderKept(placedOrder(), { name: 'Ana Souza' })
    serveOrder({
      check: () => {
        paid = true
        return HttpResponse.json({ recorded: true, seen: true, throttled: false })
      },
      payment: () => (paid ? storePayment({ enabled: false, due: null, installments: [] }) : storePayment()),
    })
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Pedido P-0231: falta pagar')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await field(wrapper, 'CPF de quem paga').setValue(cpfDigits)
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Sinal recebido!'))

    expect(say(wrapper)).toContain('Pedido confirmado.')
    expect(say(wrapper)).toContain('Pronto até sáb., 12/12/2026.')
    expect(say(wrapper)).not.toContain('se for pago hoje')
  })

  it('says "Pagamento recebido!", never "Sinal recebido!", when the checkout asked the whole order (ADR 0048 choice D)', async () => {
    let paid = false
    placedOrderKept(placedOrder({ checkout: { kind: 'deposit', amount: money(8000), expiresAt: '2030-01-02T12:00:00Z', wholeOrder: true } }), { name: 'Ana Souza' })
    serveOrder({
      check: () => {
        paid = true
        return HttpResponse.json({ recorded: true, seen: true, throttled: false })
      },
      payment: () => (paid ? storePayment({ enabled: false, due: null, installments: [] }) : storePayment({ due: { kind: 'deposit', amount: money(8000) } })),
    })
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Total do pedido: R$ 80,00')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await field(wrapper, 'CPF de quem paga').setValue(cpfDigits)
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Pagamento recebido!'))

    expect(say(wrapper)).not.toContain('Sinal recebido!')
  })

  it('stops asking and offers another code when the code expires, then asks for a new one with the same payer', async () => {
    const calls = serveOrder({ pix: storePix({ expiresAt: new Date(Date.now() + 120).toISOString() }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await payWithPix(wrapper)

    await waitFor(() => expect(say(wrapper)).toContain('Este código venceu.'))
    const asked = calls.checks
    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(calls.checks).toBe(asked)
    expect(say(wrapper)).not.toContain('Esperando o pagamento…')

    server.use(http.post('*/api/v1/store/track/:token/payment/pix', async ({ request }) => {
      calls.pix.push(await request.json())
      return HttpResponse.json(storePix())
    }))
    await button(wrapper, 'Gerar outro código').trigger('click')
    await settle()

    expect(calls.pix).toHaveLength(2)
    expect(wrapper.find('img[alt="QR Code do Pix"]').exists()).toBe(true)
    expect(say(wrapper)).not.toContain('Este código venceu.')
  })

  it('shows an expired code the server already marked expired', async () => {
    serveOrder({ payment: storePayment({ pix: storePix({ expired: true }) }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Este código venceu.')
    expect(say(wrapper)).toContain('Gerar outro código')
  })

  it('picks up a code that is still open when the page is opened again', async () => {
    const calls = serveOrder({ payment: storePayment({ pix: storePix() }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(wrapper.find('img[alt="QR Code do Pix"]').exists()).toBe(true)
    expect(say(wrapper)).toContain('Esperando o pagamento…')
    await waitFor(() => expect(calls.checks).toBeGreaterThan(0))
  })

  it('waits at least Retry-After after a 429, and never asks while the tab is hidden', async () => {
    const calls = serveOrder({
      check: () => HttpResponse.json({ status: 429, code: 'rate_limited', title: 'Muitas tentativas.' }, { status: 429, headers: { 'Content-Type': 'application/problem+json', 'Retry-After': '1' } }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await payWithPix(wrapper)

    await waitFor(() => expect(calls.checks).toBe(1))
    await new Promise((resolve) => setTimeout(resolve, 150))
    expect(calls.checks).toBe(1)
    // A 429 on a poll is no error for the client.
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('stops asking while the tab is hidden and asks again when it is shown', async () => {
    const calls = serveOrder({ payment: storePayment({ pix: storePix() }) })
    const hidden = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await new Promise((resolve) => setTimeout(resolve, 80))
    expect(calls.checks).toBe(0)
    expect(say(wrapper)).toContain('Esperando o pagamento…')

    hidden.mockReturnValue('visible')
    document.dispatchEvent(new Event('visibilitychange'))
    await waitFor(() => expect(calls.checks).toBeGreaterThan(0))
    hidden.mockRestore()
  })
})

describe('paying with card', () => {
  it('lists the installments exactly as the API priced them and goes to Asaas in the same tab', async () => {
    const calls = serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')
    await fillPayer(wrapper)

    expect(say(wrapper)).toContain('Em quantas vezes?')
    expect(say(wrapper)).toContain('1x de R$ 40,00')
    expect(say(wrapper)).toContain('3x de R$ 13,33 sem juros')
    expect(say(wrapper)).toContain('Você vai para a página segura do Asaas para digitar o cartão.')

    const three = wrapper.findAll('input[type="radio"]')[1]
    await three?.setValue(true)
    await button(wrapper, 'Continuar para o pagamento').trigger('click')
    await settle()

    expect(calls.card).toEqual([{ name: 'Ana Souza', cpf: cpfDigits, useOrderDocument: false, installments: 3 }])
    expect(leave).toHaveBeenCalledWith('https://sandbox.asaas.com/i/abc123')
    expect(openInNewTab).not.toHaveBeenCalled()
  })

  it('words a line the client pays interest on with its total', async () => {
    serveOrder({
      payment: storePayment({
        clientPaysInterest: true,
        installments: [
          { count: 1, installment: money(10000), first: money(10000), total: money(10000), cardSurcharge: money(0) },
          { count: 3, installment: money(10052), first: money(10052), total: money(30156), cardSurcharge: money(156) },
        ],
      }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')

    expect(say(wrapper)).toContain('1x de R$ 100,00')
    expect(say(wrapper)).toContain('3x de R$ 100,52 (total R$ 301,56)')
  })

  it('never says "sem juros" when the offer says the client pays interest, even on a line with no surcharge (ADR 0048)', async () => {
    serveOrder({
      payment: storePayment({
        clientPaysInterest: true,
        installments: [
          { count: 1, installment: money(10000), first: money(10000), total: money(10000), cardSurcharge: money(0) },
          { count: 3, installment: money(3334), first: money(3332), total: money(10000), cardSurcharge: money(0) },
        ],
      }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')

    expect(say(wrapper)).toContain('3x de R$ 33,34 (total R$ 100,00)')
    expect(say(wrapper)).not.toContain('sem juros')
  })

  it('never says "sem juros" on a line that carries a surcharge, whatever the flag says', async () => {
    serveOrder({
      payment: storePayment({
        clientPaysInterest: false,
        installments: [
          { count: 1, installment: money(10000), first: money(10000), total: money(10000), cardSurcharge: money(0) },
          { count: 3, installment: money(10052), first: money(10052), total: money(30156), cardSurcharge: money(156) },
        ],
      }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')

    expect(say(wrapper)).toContain('3x de R$ 100,52 (total R$ 301,56)')
    expect(say(wrapper)).not.toContain('sem juros')
  })

  it('opens Asaas in a new tab, and keeps this page asking, when Asaas will not return the client', async () => {
    const calls = serveOrder({ card: HttpResponse.json(storeCard({ returnDropped: true })) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')
    await fillPayer(wrapper)
    await button(wrapper, 'Continuar para o pagamento').trigger('click')
    await settle()

    expect(openInNewTab).toHaveBeenCalledWith('https://sandbox.asaas.com/i/abc123')
    expect(leave).not.toHaveBeenCalled()
    expect(say(wrapper)).toContain('Pagamento em análise. Avisamos aqui assim que for aprovado.')
    expect(link(wrapper, 'Abrir a página de pagamento').attributes('href')).toBe('https://sandbox.asaas.com/i/abc123')
    await waitFor(() => expect(calls.checks).toBeGreaterThan(0))
  })

  it('says the payment is under review when the client comes back from Asaas, and turns paid when it is', async () => {
    let paid = false
    serveOrder({
      payment: () => (paid ? storePayment({ enabled: false, due: null, installments: [] }) : storePayment({ card: storeCard() })),
      check: () => HttpResponse.json({ recorded: paid, seen: paid, throttled: false }),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(say(wrapper)).toContain('Pagamento em análise. Avisamos aqui assim que for aprovado.')
    paid = true
    await waitFor(() => expect(say(wrapper)).toContain('Sinal recebido!'))
    expect(say(wrapper)).not.toContain('Pagamento em análise.')
  })

  it('lets the client choose another way while a card payment is open', async () => {
    serveOrder({ payment: storePayment({ card: storeCard() }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Escolher outra forma de pagar').trigger('click')

    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
    expect(say(wrapper)).not.toContain('Pagamento em análise.')
  })
})

describe('what goes wrong while paying', () => {
  it.each([
    ['provider_unavailable', 503, 'Não foi possível abrir o pagamento agora. Tente de novo em instantes.'],
    ['amount_changed', 409, 'O valor do pedido mudou. Confira e tente de novo.'],
  ])('says the page sentence of %s', async (code, status, sentence) => {
    const calls = serveOrder({ pix: () => problem(status, code, {}, status === 503 ? { 'Retry-After': '5' } : {}) as Response })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)

    expect(wrapper.get('[role="alert"]').text()).toBe(sentence)
    expect(calls.pix).toHaveLength(1)
    // The form stays, so the client can try again.
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('reads the block again after "O valor do pedido mudou"', async () => {
    const calls = serveOrder({ pix: () => problem(409, 'amount_changed') })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    const before = calls.payments

    await payWithPix(wrapper)

    expect(calls.payments).toBe(before + 1)
  })

  it('says "Muitas tentativas" with the wait of Retry-After', async () => {
    serveOrder({ pix: () => problem(429, 'rate_limited', {}, { 'Retry-After': '120' }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)

    expect(wrapper.get('[role="alert"]').text()).toBe('Muitas tentativas. Tente de novo em 2 minutos.')
  })

  it('shows the server field messages as the product words them', async () => {
    serveOrder({ pix: () => problem(400, 'invalid', { errors: [{ field: 'cpf', message: 'CPF inválido no Asaas: 52998224725' }] }) })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)

    expect(say(wrapper)).toContain('Confira o CPF.')
    expect(say(wrapper)).not.toContain('Asaas: 5299')
  })

  it.each(['online_payment_off', 'below_minimum'])('stops offering payment on %s, with no sentence of its own', async (code) => {
    let off = false
    serveOrder({
      pix: () => {
        off = true
        return problem(code === 'below_minimum' ? 400 : 409, code)
      },
      payment: () => (off ? storePayment({ enabled: false, belowMinimum: true, installments: [] }) : storePayment()),
    })
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)

    // The block is not offered any more: the amounts and "Falar com a loja" stay, with no PIX key and no sentence of its own.
    expect(say(wrapper)).not.toMatch(/Combine o pagamento|Chave PIX/)
    expect(say(wrapper)).toMatch(/Falta\s*R\$ 80,00/)
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  // Found by the step 10.11 end to end: the store function refused the
  // attempt, the block still offered payment, and the page re-showed the form
  // with no word, so the tap seemed to do nothing.
  it.each([
    ['online_payment_off', 'Não foi possível abrir o pagamento agora. Tente de novo em instantes.'],
    ['amount_changed', 'O valor do pedido mudou. Confira e tente de novo.'],
  ])('says why a payment the block still offers was refused (%s), with the focus on the sentence', async (code, sentence) => {
    for (const pay of ['Pix', 'card'] as const) {
      serveOrder(pay === 'Pix' ? { pix: () => problem(409, code) } : { card: problem(409, code) })
      const { wrapper } = await openStore('/p/tok_abc123')
      await settle()

      if (pay === 'Pix') await payWithPix(wrapper)
      else {
        await button(wrapper, 'Pagar com cartão').trigger('click')
        await settle()
        await fillPayer(wrapper)
        await button(wrapper, 'Continuar para o pagamento').trigger('click')
        await settle()
      }

      const alert = wrapper.get('[role="alert"]')
      expect(alert.text(), pay).toBe(sentence)
      expect(document.activeElement, pay).toBe(alert.element)
      wrapper.unmount()
    }
  })

  it('sends one request for a double tap', async () => {
    const calls = serveOrder()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await fillPayer(wrapper)

    const send = button(wrapper, 'Pagar com Pix')
    await send.trigger('click')
    await send.trigger('click')
    await settle()

    expect(calls.pix).toHaveLength(1)
  })
})

describe('the CPF', () => {
  it('is never stored in a storage, an address or the page state, in the Pix or the card flow', async () => {
    const calls = serveOrder()
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    await payWithPix(wrapper)
    expect(calls.pix).toHaveLength(1)

    const keep = (): string => JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage }, href: window.location.href, route: router.currentRoute.value.fullPath })
    expect(keep()).not.toContain(cpfDigits)
    expect(keep()).not.toContain(cpfTyped)
    const pinia = (wrapper.vm.$.appContext.config.globalProperties.$pinia as { state: { value: unknown } }).state.value
    // The state holds the payment block, so a CPF in it would show.
    expect(JSON.stringify(pinia)).toContain('"payment"')
    expect(JSON.stringify(pinia)).toContain(storePix().payload)
    expect(JSON.stringify(pinia)).not.toContain(cpfDigits)
    expect(JSON.stringify(pinia)).not.toContain(cpfTyped)
  })

  it('is kept out of the card flow too', async () => {
    serveOrder()
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Pagar com cartão').trigger('click')
    await fillPayer(wrapper)
    await button(wrapper, 'Continuar para o pagamento').trigger('click')
    await settle()

    const everything = JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage }, route: router.currentRoute.value.fullPath, url: vi.mocked(leave).mock.calls })
    expect(everything).not.toContain(cpfDigits)
    const pinia = (wrapper.vm.$.appContext.config.globalProperties.$pinia as { state: { value: unknown } }).state.value
    expect(JSON.stringify(pinia)).not.toContain(cpfDigits)
  })
})

describe('Pedido feito', () => {
  it('offers the order\'s own document right after Finalizar, and sends no CPF when it is used', async () => {
    placedOrderKept(placedOrder(), { orderDocument: true })
    const calls = serveOrder()
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    await button(wrapper, 'Pagar com Pix').trigger('click')
    expect((field(wrapper, 'Usar o CPF/CNPJ informado no pedido').element as HTMLInputElement).checked).toBe(true)
    await field(wrapper, 'Nome de quem paga').setValue('Ana Souza')
    await button(wrapper, 'Pagar com Pix').trigger('click')
    await settle()

    expect(calls.pix).toEqual([{ name: 'Ana Souza', useOrderDocument: true }])
  })

  it('offers Pix and card for what the checkout asks when the account is approved, with the deadline and no PIX key', async () => {
    placedOrderKept(placedOrder())
    serveOrder()
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Pedido P-0231: falta pagar')
    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(say(wrapper)).toContain('Pronto até sáb., 12/12/2026, se for pago hoje.')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
    expect(button(wrapper, 'Pagar com cartão').exists()).toBe(true)
    expect(say(wrapper)).not.toMatch(/Chave PIX|Pagar depois|Combine o pagamento|comprovante/)
  })

  it('asks the whole order, "Total do pedido", when no sinal is due', async () => {
    placedOrderKept(placedOrder({ deposit: money(0), noDepositDue: true, checkout: { kind: 'balance', amount: money(8000), expiresAt: '2030-01-02T12:00:00Z' } }))
    serveOrder({ payment: storePayment({ due: { kind: 'balance', amount: money(8000) } }) })
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Total do pedido: R$ 80,00')
    expect(say(wrapper)).not.toContain('Sinal:')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it('says the payment cannot be opened, with "Tentar de novo", when reading it failed, and asks again on the button', async () => {
    placedOrderKept(placedOrder())
    serveOrder()
    let reads = 0
    server.use(
      http.get('*/api/v1/store/track/:token/payment', () => {
        reads += 1
        return reads === 1 ? problem(503, 'unavailable') : HttpResponse.json(storePayment())
      }),
    )
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Não foi possível abrir o pagamento agora. Tente de novo em instantes.')
    expect(say(wrapper)).not.toMatch(/Chave PIX|Combine o pagamento/)

    await button(wrapper, 'Tentar de novo').trigger('click')
    await settle()

    expect(say(wrapper)).not.toContain('Não foi possível abrir o pagamento agora.')
    expect(button(wrapper, 'Pagar com Pix').exists()).toBe(true)
  })

  it.each([
    ['a 404 (online payment is off)', () => problem(404, 'not_found')],
    ['nothing due', () => HttpResponse.json(storePayment({ enabled: false, due: null, installments: [] }))],
  ])('offers "Falar com a loja", not an alert, when the store offers no way to pay: %s', async (_name, answer) => {
    placedOrderKept(placedOrder())
    serveOrder()
    server.use(http.get('*/api/v1/store/track/:token/payment', answer))
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(say(wrapper)).not.toContain('Tentar de novo')
    const talk = wrapper.get('main').findAll('a').filter((a) => a.text() === 'Falar com a loja')
    expect(talk).toHaveLength(1)
    expect(talk[0]?.attributes('href')).toContain('https://wa.me/')
  })

  it('shows what is asked, and asks nothing of the payment route, for a retried order, which has no link and so no token', async () => {
    placedOrderKept(placedOrder({ trackingUrl: undefined, replayed: true }))
    const calls = serveOrder()
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(say(wrapper)).toContain('Pague até')
    expect(say(wrapper)).toContain('Sinal: R$ 40,00')
    expect(say(wrapper)).not.toMatch(/Combine o pagamento|Chave PIX/)
    expect(() => button(wrapper, 'Pagar com Pix')).toThrow()
    expect(calls.payments).toBe(0)
  })
})
