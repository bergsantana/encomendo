import type { StoreQuote } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { clientSession } from './api'
import { button, buttonNamed, field, link, openStore, problem, type Seen, say, serveStore, settle, typeDocument } from './testing/app'
import { asOrder, ids, looseItem, money, placedOrder, quoteOf, seatKit, storeCatalog, storePage } from './testing/fixtures'
import { waitFor } from './testing/waits'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  clientSession.clear()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

/** priceOf quotes `lines` lines at R$ 80,00 each, so a total only the server could have added up. */
function priceOf(body: unknown): StoreQuote {
  const lines = (body as { lines: { quantity?: number }[] }).lines
  const total = lines.reduce((sum, line) => sum + 8000 * (line.quantity ?? 1), 0)
  const handover = (body as { handover: string }).handover
  return quoteOf({
    lines: lines.map((line) => ({
      price: money(8000 * (line.quantity ?? 1)),
      items: [{ name: 'Espelho retrovisor', quantity: line.quantity ?? 1, unitPrice: money(8000), options: [], readyNow: false }],
    })),
    total: money(total),
    deposit: money(total / 2),
    freightToAgree: handover === 'delivery',
  })
}

/** saveCart puts a cart in this tab, as an earlier visit of the same tab left it. */
function saveCart(entries: { name: string; line: Record<string, unknown> }[], handover = 'pickup'): void {
  sessionStorage.setItem('encomendo:store:altarpm:cart', JSON.stringify({ entries, handover, seen: null }))
}

const mirrorEntry = { name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 1 } }

describe('Monte o seu', () => {
  it('adds an item, shows the bar with the quote and steps the quantity', async () => {
    const seen = serveStore(server, { quote: priceOf })
    const { wrapper, router } = await openStore('/monte')

    await buttonNamed(wrapper, 'Adicionar Espelho retrovisor').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('1 peça · R$ 80,00'))
    expect(seen.quotes).toHaveLength(1)

    await buttonNamed(wrapper, 'Aumentar Espelho retrovisor').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('2 peças · R$ 160,00'))

    await buttonNamed(wrapper, 'Diminuir Espelho retrovisor').trigger('click')
    await buttonNamed(wrapper, 'Diminuir Espelho retrovisor').trigger('click')
    await waitFor(() => expect(say(wrapper)).not.toContain('peça · R$'))

    await buttonNamed(wrapper, 'Adicionar Espelho retrovisor').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('1 peça · R$ 80,00'))
    await button(wrapper, 'Ver pedido').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/pedido')
  })

  it('filters by category chip and by search, and says when nothing is found', async () => {
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/monte')

    await button(wrapper, 'Capas').trigger('click')
    expect(say(wrapper)).toContain('Capa de banco')
    expect(say(wrapper)).not.toContain('Espelho retrovisor')

    await button(wrapper, 'Todas').trigger('click')
    await field(wrapper, 'Buscar peça').setValue('ESPELHO')
    expect(say(wrapper)).toContain('Espelho retrovisor')
    expect(say(wrapper)).not.toContain('Capa de banco')

    await field(wrapper, 'Buscar peça').setValue('xyz')
    expect(say(wrapper)).toContain('Nada encontrado.')
  })

  it('says "Nada disponível no momento." for an empty catalog', async () => {
    serveStore(server, { catalog: storeCatalog({ items: [], categories: [] }) })
    const { wrapper } = await openStore('/monte')

    expect(say(wrapper)).toContain('Nada disponível no momento.')
  })

  it('opens the options sheet for an item with options and waits for the required choice', async () => {
    const seen = serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/monte')

    await buttonNamed(wrapper, 'Adicionar Capa de banco').trigger('click')
    const sheet = wrapper.get('[role="dialog"]')
    await sheet.findAll('button').find((candidate) => candidate.text() === 'Adicionar')?.trigger('click')
    expect(say(sheet)).toContain('Escolha Cor da capa.')
    expect(seen.quotes).toHaveLength(0)

    await sheet.get('input[type="radio"]').setValue(true)
    await sheet.findAll('button').find((candidate) => candidate.text() === 'Adicionar')?.trigger('click')

    await waitFor(() => expect(seen.quotes).toHaveLength(1))
    expect((seen.quotes[0]?.body as { lines: unknown[] }).lines).toEqual([
      { itemId: ids.itemWithOption, quantity: 1, options: [{ itemId: ids.itemWithOption, optionId: ids.option, choiceId: ids.red }] },
    ])
  })

  it('asks the choice again on "+" of an item with options, and takes one off on "−"', async () => {
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/monte')
    await buttonNamed(wrapper, 'Adicionar Capa de banco').trigger('click')
    await wrapper.get('[role="dialog"] input[type="radio"]').setValue(true)
    await wrapper.get('[role="dialog"]').findAll('button').find((candidate) => candidate.text() === 'Adicionar')?.trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('1 peça'))

    await buttonNamed(wrapper, 'Aumentar Capa de banco').trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
    await wrapper.get('[role="dialog"]').findAll('button').find((candidate) => candidate.text() === 'Cancelar')?.trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    await buttonNamed(wrapper, 'Diminuir Capa de banco').trigger('click')
    await waitFor(() => expect(say(wrapper)).not.toContain('peça · R$'))
  })

  it('sends a store with no Monte o seu back to its page', async () => {
    serveStore(server, { page: storePage({ sections: { kits: true, build: false, tracking: false } }) })
    const { router } = await openStore('/monte')

    await waitFor(() => expect(router.currentRoute.value.path).toBe('/'))
  })

  it('shows "Pronta entrega" when the quote says the item is available', async () => {
    serveStore(server, {
      quote: () => quoteOf({ lines: [{ price: money(8000), items: [{ name: 'Espelho retrovisor', quantity: 1, unitPrice: money(8000), options: [], readyNow: true }] }] }),
    })
    const { wrapper } = await openStore('/monte')

    await buttonNamed(wrapper, 'Adicionar Espelho retrovisor').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Pronta entrega'))
  })
})

describe('the kit', () => {
  const kitPath = `/kits/${ids.kit}`

  it('shows the kit, its price block and the items with Trocar', async () => {
    serveStore(server)
    const { wrapper } = await openStore(kitPath)

    expect(say(wrapper)).toContain('Kit Banco Touring')
    expect(say(wrapper)).toContain('1× Banco Touring')
    expect(say(wrapper)).toContain('2× Manopla')
    expect(say(wrapper)).toContain('Kit: R$ 900,00')
    expect(say(wrapper)).toContain('Separados: R$ 1.000,00')
    expect(buttonNamed(wrapper, 'Trocar Banco Touring').exists()).toBe(true)
    expect(() => buttonNamed(wrapper, 'Trocar Manopla')).toThrow()
  })

  it('reads a kit the filter hides when the client opens its link', async () => {
    serveStore(server, { catalog: storeCatalog({ kits: [] }) })
    server.use(http.get(`*/api/v1/store/kits/${ids.kit}`, () => HttpResponse.json(seatKit())))
    const { wrapper } = await openStore(kitPath)

    expect(say(wrapper)).toContain('Kit Banco Touring')
  })

  it('says the kit is no longer offered', async () => {
    serveStore(server, { catalog: storeCatalog({ kits: [] }) })
    server.use(http.get(`*/api/v1/store/kits/${ids.kit}`, () => problem(404, 'not_found')))
    const { wrapper } = await openStore(kitPath)

    expect(say(wrapper)).toContain('Este kit não está mais disponível.')
  })

  it('waits for the required option, then swaps an item and adds the kit to the order', async () => {
    const seen = serveStore(server, { quote: () => quoteOf({ lines: [{ price: money(104000), items: [{ name: 'Banco Sport', quantity: 1, unitPrice: money(82000), options: [], readyNow: false }] }], total: money(104000) }) })
    const { wrapper, router } = await openStore(kitPath)

    await button(wrapper, 'Adicionar ao pedido').trigger('click')
    expect(say(wrapper)).toContain('Escolha Cor da costura.')
    expect(say(wrapper)).not.toContain('Kit adicionado ao pedido.')

    await wrapper.findAll('input[type="radio"]')[0]?.setValue(true)
    await buttonNamed(wrapper, 'Trocar Banco Touring').trigger('click')
    const sheet = wrapper.get('[role="dialog"]')
    expect(say(sheet)).toContain('+ R$ 120,00')
    expect(say(sheet)).toContain('Pronto em até 14 dias')
    expect(say(sheet)).toContain('Com esta troca o kit perde o desconto e passa a custar R$ 1.020,00.')

    await sheet.findAll('button').find((candidate) => candidate.text() === 'Usar esta')?.trigger('click')
    await settle()
    // The option-only quote and the swap quote are sent a moment apart and a loaded machine records them in either order, so pick the one that carries the swap instead of the last one.
    type KitQuoteBody = { lines: { kitId: string; swaps?: unknown[]; options: unknown[] }[] }
    const swapQuoteOf = () => seen.quotes.map((quote) => quote.body as KitQuoteBody).find((body) => body.lines[0]?.swaps !== undefined)
    await waitFor(() => expect(swapQuoteOf()).toBeDefined())
    await waitFor(() => expect(say(wrapper)).toContain('Kit: R$ 1.040,00'))
    expect(say(wrapper)).toContain('1× Banco Sport')
    const swapQuote = swapQuoteOf()
    expect(swapQuote?.lines[0]?.swaps).toEqual([{ itemId: ids.seat, withItemId: ids.seatAlt }])
    expect(swapQuote?.lines[0]?.options).toHaveLength(1)

    await button(wrapper, 'Adicionar ao pedido').trigger('click')
    expect(say(wrapper)).toContain('Kit adicionado ao pedido.')
    await waitFor(() => expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:cart') ?? 'null')?.entries).toHaveLength(1))
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:cart') ?? 'null').entries[0].line).toEqual({
      kitId: ids.kit,
      swaps: [{ itemId: ids.seat, withItemId: ids.seatAlt }],
      options: [{ itemId: ids.seat, optionId: ids.option, choiceId: ids.red }],
    })

    await button(wrapper, 'Ver pedido').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/pedido')
  })

  it('goes back to the original item', async () => {
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore(kitPath)
    await wrapper.findAll('input[type="radio"]')[0]?.setValue(true)
    await buttonNamed(wrapper, 'Trocar Banco Touring').trigger('click')
    await wrapper.get('[role="dialog"]').findAll('button').find((candidate) => candidate.text() === 'Usar esta')?.trigger('click')
    await settle()

    await buttonNamed(wrapper, 'Trocar Banco Sport').trigger('click')
    await button(wrapper, 'Voltar ao original').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('1× Banco Touring')
  })
})

describe('Seu pedido', () => {
  it('shows the lines, the total, the sinal and the date from the quote, and removes a line', async () => {
    saveCart([mirrorEntry, { name: 'Espelho retrovisor', line: { itemId: ids.item, quantity: 2, options: [{ itemId: ids.item, optionId: ids.option, choiceId: ids.red }] } }])
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('Total'))

    expect(say(wrapper)).toContain('R$ 240,00')
    expect(say(wrapper)).toContain('Sinal para confirmar')
    expect(say(wrapper)).toContain('R$ 120,00 (50%)')
    expect(say(wrapper)).toContain('Pronto até sáb., 12/12/2026')
    expect(say(wrapper)).toContain('Se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.')

    await wrapper.findAll('button').filter((candidate) => candidate.text() === 'Remover')[0]?.trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('R$ 160,00'))
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:cart') ?? 'null').entries).toHaveLength(1)
  })

  it('says it is empty, with the two ways to fill it', async () => {
    serveStore(server)
    const { wrapper, router } = await openStore('/pedido')

    expect(say(wrapper)).toContain('Seu pedido está vazio.')
    await button(wrapper, 'Monte o seu').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/monte')
  })

  it('warns that the price or the date moved while the client was away', async () => {
    sessionStorage.setItem('encomendo:store:altarpm:cart', JSON.stringify({ entries: [mirrorEntry], handover: 'pickup', seen: { totalCents: 7000, readyBy: '2026-12-10' } }))
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('O preço ou o prazo mudou. Confira antes de continuar.'))
  })

  it('names an item no longer offered and blocks Continuar until it is removed', async () => {
    saveCart([mirrorEntry])
    serveStore(server)
    server.use(http.post('*/api/v1/store/quote', () => problem(404, 'not_on_store', { errors: [{ field: 'lines[0]', message: 'Item indisponível.' }] })))
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('Espelho retrovisor não está mais disponível. Remova para continuar.'))

    expect(say(wrapper)).not.toContain('Continuar')
    await buttonNamed(wrapper, 'Remover Espelho retrovisor').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Seu pedido está vazio.')
  })

  it('asks the CEP of a delivery and says the frete is to agree when the store has no option at all', async () => {
    saveCart([mirrorEntry], 'delivery')
    const seen = serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/pedido')
    await waitFor(() => expect(say(wrapper)).toContain('Total'))

    // Until the options were asked, the page does not claim there is none.
    expect(say(wrapper)).toContain('O frete não entra no sinal.')
    expect(say(wrapper)).not.toContain('Frete a combinar com a loja')

    await field(wrapper, 'CEP').setValue('69050-000')
    await button(wrapper, 'Calcular').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Frete a combinar com a loja'))
    expect(say(wrapper)).toContain('A loja combina o frete com você pelo WhatsApp.')
    expect(seen.shippings[0]?.body).toEqual({ lines: [{ itemId: ids.item, quantity: 1 }], cep: '69050000' })
  })

  it('offers to try again when the total cannot be updated', async () => {
    saveCart([mirrorEntry])
    serveStore(server)
    server.use(http.post('*/api/v1/store/quote', () => problem(503, 'unavailable')))
    const { wrapper } = await openStore('/pedido')

    await waitFor(() => expect(say(wrapper)).toContain('O servidor não respondeu. Tente de novo em instantes.'))
    expect(button(wrapper, 'Tentar de novo').exists()).toBe(true)
  })
})

describe('an order with no sinal due', () => {
  const noSinal = () => quoteOf({ deposit: money(0), depositPercent: 0, noDepositDue: true })

  it('says there is no sinal in "Seu pedido", in Finalizar and in the cart bar', async () => {
    saveCart([mirrorEntry])
    serveStore(server, { quote: noSinal })
    const cart = await openStore('/pedido')
    await waitFor(() => expect(say(cart.wrapper)).toContain('Sem sinal: o pedido é confirmado ao ser feito.'))

    expect(say(cart.wrapper)).not.toContain('Sinal para confirmar')
    expect(say(cart.wrapper)).toContain('Pronto até sáb., 12/12/2026')
    expect(say(cart.wrapper)).toContain('Se o pedido for feito hoje.')
    expect(say(cart.wrapper)).not.toContain('Se o sinal for pago hoje')

    const checkout = await openStore('/finalizar')
    await waitFor(() => expect(say(checkout.wrapper)).toContain('Sem sinal: o pedido é confirmado ao ser feito.'))
    expect(say(checkout.wrapper)).not.toContain('Sinal para confirmar')
  })

  it('shows the cart bar hint "Se o pedido for feito hoje." on the store page', async () => {
    saveCart([mirrorEntry])
    serveStore(server, { quote: noSinal })
    const { wrapper } = await openStore('/monte')

    await waitFor(() => expect(say(wrapper)).toContain('Se o pedido for feito hoje.'))
    expect(say(wrapper)).not.toContain('Se o sinal for pago hoje.')
  })

  it('still asks for the sinal when the server says one is due', async () => {
    saveCart([mirrorEntry])
    serveStore(server, { quote: priceOf })
    const { wrapper } = await openStore('/pedido')

    await waitFor(() => expect(say(wrapper)).toContain('Sinal para confirmar'))
    expect(say(wrapper)).toContain('Se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.')
    expect(say(wrapper)).not.toContain('Sem sinal')
  })
})

describe('Finalizar', () => {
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

  async function openCheckout(handover = 'pickup') {
    saveCart([mirrorEntry], handover)
    serveStore(server, { quote: priceOf })
    const opened = await openStore('/finalizar')
    await waitFor(() => expect(say(opened.wrapper)).toContain('Sinal para confirmar'))
    return opened
  }

  it('asks the words of the design document and shows the pickup address', async () => {
    const { wrapper } = await openCheckout()

    expect(say(wrapper)).toContain('Seus dados')
    expect(say(wrapper)).toContain('Com DDD, como (92) 99123-4567. A loja fala com você por ele.')
    expect(say(wrapper)).toContain('Opcional. Enviamos a confirmação e o link do pedido.')
    expect(say(wrapper)).toContain('Como você recebe')
    expect(say(wrapper)).toContain('Rua das Flores, 10')
    expect(say(wrapper)).toContain('Observação para a loja')
    expect(say(wrapper)).toContain('Sinal para confirmar')
    expect(button(wrapper, 'Fazer pedido').exists()).toBe(true)
  })

  it('refuses an empty form with the messages next to the fields and sends nothing', async () => {
    const { wrapper } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Informe seu nome.')
    expect(say(wrapper)).toContain('Informe seu WhatsApp.')
    expect(say(wrapper)).toContain('Informe o CPF ou o CNPJ.')
    expect(field(wrapper, 'Nome').attributes('aria-invalid')).toBe('true')
    expect(seen).toHaveLength(0)

    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('123')
    await field(wrapper, 'E-mail').setValue('ana@')
    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Confira o número: use DDD e 8 ou 9 dígitos.')
    expect(say(wrapper)).toContain('Confira o e-mail.')
  })

  it('asks "CPF ou CNPJ" after the WhatsApp, as a choice of two and the field of the chosen one', async () => {
    const { wrapper } = await openCheckout()

    const pair = wrapper.findAll('fieldset').find((candidate) => candidate.find('legend').text() === 'CPF ou CNPJ')
    expect(pair?.findAll('input[type="radio"]')).toHaveLength(2)
    expect(pair?.text()).toContain('Para a nota, a etiqueta e o pagamento. A loja guarda com segurança.')
    expect(pair?.findAll('label').map((label) => label.text())).toEqual(['CPF', 'CNPJ', 'CPF'])

    await pair?.findAll('input[type="radio"]')[1]?.setValue(true)

    expect(pair?.findAll('label').map((label) => label.text())).toEqual(['CPF', 'CNPJ', 'CNPJ'])
  })

  it('checks the document of the chosen kind before sending', async () => {
    const { wrapper } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '529.982.247-26')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Confira o CPF.')

    await typeDocument(wrapper, '11222333000182', 'cnpj')
    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Confira o CNPJ.')
    expect(seen).toHaveLength(0)
  })

  it('sends an alphanumeric CNPJ as its characters, and the page never shows the document back', async () => {
    const { wrapper, router } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await field(wrapper, 'Nome').setValue('Oficina Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '12abc34501de35', 'cnpj')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))

    expect(asOrder(seen[0]?.body).contact).toMatchObject({ document: { kind: 'cnpj', value: '12ABC34501DE35' } })
    await waitFor(() => expect(say(wrapper)).toContain('feito!'))
    expect(say(wrapper)).not.toMatch(/12\.?ABC|34501DE/)
    expect(JSON.stringify(sessionStorage) + JSON.stringify(localStorage)).not.toMatch(/12ABC34501DE35|12\.ABC/)
    expect(JSON.stringify(sessionStorage)).not.toMatch(/12ABC34501DE35|12\.ABC/)
  })

  it('shows the API message of a refused document under the field', async () => {
    const { wrapper } = await openCheckout()
    serveOrders(() => problem(400, 'invalid', { errors: [{ field: 'contact.document.value', message: 'Confira o CPF.' }] }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Confira o CPF.'))
    expect(say(wrapper)).toContain('Confira os campos destacados.')
  })

  it('refuses a note over 500 characters', async () => {
    const { wrapper } = await openCheckout()
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('(92) 99123-4567')
    await typeDocument(wrapper, '52998224725')
    await field(wrapper, 'Observação para a loja').setValue('x'.repeat(501))

    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Use uma observação de até 500 caracteres.')
  })

  it('places a pickup order with the digits of the WhatsApp, never filling the honeypot, and shows the confirmation', async () => {
    const { wrapper, router } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await field(wrapper, 'Nome').setValue('  Ana Souza ')
    await field(wrapper, 'WhatsApp').setValue('(92) 99123-4567')
    await typeDocument(wrapper, '52998224725')
    await field(wrapper, 'E-mail').setValue('ana@example.com')
    await field(wrapper, 'Observação para a loja').setValue('Entregar à tarde')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))

    expect(seen).toHaveLength(1)
    expect(asOrder(seen[0]?.body)).toEqual({
      lines: [{ itemId: ids.item, quantity: 1 }],
      handover: 'pickup',
      contact: { name: 'Ana Souza', phone: '5592991234567', document: { kind: 'cpf', value: '52998224725' }, email: 'ana@example.com', note: 'Entregar à tarde' },
      expected: { totalCents: 8000, readyBy: '2026-12-12', checkout: false },
    })
    expect(seen[0]?.body).not.toHaveProperty('website')
    expect(seen[0]?.key).toBeTruthy()
    await waitFor(() => expect(say(wrapper)).toContain('feito!'))
    // The CPF is sent and forgotten: not in the tab's storage, not in the form's state, not on the confirmation.
    const pinia = (wrapper.vm.$.appContext.config.globalProperties.$pinia as { state: { value: unknown } }).state.value
    expect(JSON.stringify(pinia)).not.toMatch(/52998224725|529\.982\.247/)
    expect(JSON.stringify(sessionStorage) + JSON.stringify(localStorage)).not.toMatch(/52998224725|529\.982\.247/)
    expect(say(wrapper)).not.toMatch(/52998224725|529\.982\.247/)
  })

  it('hides the honeypot from people and assistive technology', async () => {
    const { wrapper } = await openCheckout()

    // A neutral name: the JSON key is `website`, the field's own name tells a form filler nothing.
    const trap = wrapper.get('input[name="homepage"]')
    expect(wrapper.find('input[name="website"]').exists()).toBe(false)
    expect(trap.attributes('tabindex')).toBe('-1')
    expect(trap.element.closest('[aria-hidden="true"]')).not.toBeNull()
    expect(trap.element.closest('[inert]')).not.toBeNull()
    expect((trap.element as HTMLInputElement).value).toBe('')
    expect(wrapper.findAll('label').some((label) => /website/i.test(label.text()))).toBe(false)
  })

  it('asks the address of a delivery and sends it, with the CEP as digits', async () => {
    const { wrapper } = await openCheckout('delivery')
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()
    expect(say(wrapper)).toContain('Confira o CEP: use 8 dígitos.')
    expect(say(wrapper)).toContain('Informe a rua.')
    expect(say(wrapper)).toContain('Informe a cidade.')
    expect(say(wrapper)).toContain('Escolha a UF.')
    expect(seen).toHaveLength(0)

    await field(wrapper, 'CEP').setValue('69000-000')
    await field(wrapper, 'Rua').setValue('Rua A')
    await field(wrapper, 'Número').setValue('10')
    await field(wrapper, 'Cidade').setValue('Manaus')
    await wrapper.get('select').setValue('AM')
    // The store has no frete option: the CEP asks, and the page says it is to agree.
    await waitFor(() => expect(say(wrapper)).toContain('Frete a combinar com a loja'))
    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(seen).toHaveLength(1))

    expect(asOrder(seen[0]?.body).handover).toBe('delivery')
    expect(asOrder(seen[0]?.body).shippingOptionId).toBeUndefined()
    expect(asOrder(seen[0]?.body).address).toEqual({ cep: '69000000', street: 'Rua A', number: '10', complement: '', district: '', city: 'Manaus', state: 'AM' })
  })

  it('switches the handover and asks the quote again', async () => {
    const { wrapper } = await openCheckout()

    await field(wrapper, 'Entrega').setValue(true)

    await waitFor(() => expect(say(wrapper)).toContain('O frete não entra no sinal.'))
  })

  it('shows "Enviando seu pedido…" while it sends', async () => {
    const { wrapper } = await openCheckout()
    server.use(http.post('*/api/v1/store/orders', async () => {
      await new Promise((resolve) => setTimeout(resolve, 100))
      return HttpResponse.json(placedOrder(), { status: 201 })
    }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Enviando seu pedido…'))
  })

  it('maps the API field messages next to the fields', async () => {
    const { wrapper } = await openCheckout()
    serveOrders(() => problem(400, 'invalid', { errors: [{ field: 'contact.phone', message: 'Confira o número: use DDD e 8 ou 9 dígitos.' }] }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Confira os campos destacados.'))

    expect(field(wrapper, 'WhatsApp').attributes('aria-invalid')).toBe('true')
    expect(say(wrapper)).toContain('Confira o número: use DDD e 8 ou 9 dígitos.')
  })

  it('shows the new summary when the cart changed on the server, and sends again', async () => {
    const { wrapper, router } = await openCheckout()
    const seen = serveOrders(
      () => problem(409, 'store_quote_changed', { quote: quoteOf({ total: money(9000), deposit: money(4500), readyBy: '2026-12-14' }) }),
      () => HttpResponse.json(placedOrder(), { status: 201 }),
    )
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(say(wrapper)).toContain('Algo mudou no seu pedido. Confira o resumo e envie de novo.'))
    expect(say(wrapper)).toContain('R$ 90,00')
    expect(say(wrapper)).toContain('seg., 14/12/2026')
    expect(say(wrapper)).toContain('O preço ou o prazo mudou. Confira antes de continuar.')

    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))
    expect(asOrder(seen[1]?.body).expected).toEqual({ totalCents: 9000, readyBy: '2026-12-14', checkout: false })
  })

  it('words the rate limit', async () => {
    const { wrapper } = await openCheckout()
    server.use(http.post('*/api/v1/store/orders', () => problem(429, 'rate_limited', {}, { 'Retry-After': '45' })))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Muitos pedidos em pouco tempo. Tente de novo em 45 segundos ou fale com a loja.'))
  })

  it('names an item gone and offers the way back to the order', async () => {
    const { wrapper } = await openCheckout()
    serveOrders(() => problem(404, 'not_on_store', { errors: [{ field: 'lines[0]', message: 'Item indisponível.' }] }))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await button(wrapper, 'Fazer pedido').trigger('click')

    await waitFor(() => expect(say(wrapper)).toContain('Espelho retrovisor não está mais disponível. Remova para continuar.'))
    expect(button(wrapper, 'Voltar ao pedido').exists()).toBe(true)
    expect(button(wrapper, 'Fazer pedido').attributes('disabled')).toBeDefined()
  })

  it('fills the name from the account and confirms to the account e-mail', async () => {
    clientSession.set({ accessToken: 'tok', accessExpiresAt: '2027-01-01T00:00:00Z', account: { id: ids.kit, name: 'Ana da Conta', emails: ['ana@conta.com'], google: false, version: 1 } })
    const { wrapper } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

    expect(say(wrapper)).toContain('Confirmação para ana@conta.com')
    expect(field(wrapper, 'Seu nome').element).toHaveProperty('value', 'Ana da Conta')
    expect(wrapper.findAll('label').some((label) => label.text() === 'E-mail')).toBe(false)

    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')
    await button(wrapper, 'Fazer pedido').trigger('click')
    await waitFor(() => expect(seen).toHaveLength(1))

    expect(asOrder(seen[0]?.body).contact).toEqual({ name: 'Ana da Conta', phone: '5592991234567', document: { kind: 'cpf', value: '52998224725' }, email: 'ana@conta.com' })
  })

  it('blocks "Fazer pedido" while the total cannot be updated, and sends nothing', async () => {
    const { wrapper } = await openCheckout()
    const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
    server.use(http.post('*/api/v1/store/quote', () => problem(503, 'unavailable')))
    await field(wrapper, 'Nome').setValue('Ana')
    await field(wrapper, 'WhatsApp').setValue('92991234567')
    await typeDocument(wrapper, '52998224725')

    await field(wrapper, 'Entrega').setValue(true)
    await waitFor(() => expect(say(wrapper)).toContain('O servidor não respondeu. Tente de novo em instantes.'))

    expect(button(wrapper, 'Fazer pedido').attributes('disabled')).toBeDefined()
    await button(wrapper, 'Fazer pedido').trigger('click')
    await settle()
    expect(seen).toHaveLength(0)
    expect(say(wrapper)).not.toContain('Sinal para confirmar')
  })

  it('goes back to the summary when there is nothing to send', async () => {
    serveStore(server)
    const { router } = await openStore('/finalizar')

    await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido'))
  })

  describe('"Quero receber novidades da loja pelo WhatsApp" (ADR 0043, phase 5)', () => {
    const box = 'Quero receber novidades da loja pelo WhatsApp'

    /** openAsking opens Finalizar of a store that sends campaigns from its own WhatsApp. */
    async function openAsking(asks = true) {
      saveCart([mirrorEntry])
      serveStore(server, { quote: priceOf, page: storePage(asks ? { asksWhatsappNews: true } : {}) })
      const opened = await openStore('/finalizar')
      await waitFor(() => expect(say(opened.wrapper)).toContain('Sinal para confirmar'))
      return opened
    }

    async function fillAndPlace(wrapper: Awaited<ReturnType<typeof openStore>>['wrapper']) {
      await field(wrapper, 'Nome').setValue('Ana Souza')
      await field(wrapper, 'WhatsApp').setValue('(92) 99123-4567')
      await typeDocument(wrapper, '52998224725')
      await button(wrapper, 'Fazer pedido').trigger('click')
    }

    it('shows no box while the page does not ask', async () => {
      const { wrapper } = await openAsking(false)

      expect(say(wrapper)).not.toContain(box)
      expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    })

    it('shows the box unchecked, in the words of the privacy notice, under "Seus dados" with a hint that names the store', async () => {
      const { wrapper } = await openAsking()

      const label = wrapper.findAll('label').find((one) => one.text() === box)
      expect(label).toBeDefined()
      const checkbox = label?.get('input[type="checkbox"]')
      expect((checkbox?.element as HTMLInputElement).checked).toBe(false)
      const hint = 'Alta RPM envia ofertas e novidades pelo WhatsApp. Para parar, é só responder Parar.'
      expect(say(wrapper)).toContain(hint)
      expect(checkbox?.attributes('aria-describedby')).toBe(wrapper.findAll('p').find((one) => one.text() === hint)?.attributes('id'))
      expect(wrapper.findAll('fieldset').find((one) => one.get('legend').text() === 'Seus dados')?.text()).toContain(box)
    })

    it('sends `whatsappNews: true` only when the client checks the box', async () => {
      const { wrapper, router } = await openAsking()
      const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
      await wrapper.findAll('label').find((one) => one.text() === box)?.get('input').setValue(true)

      await fillAndPlace(wrapper)
      await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))

      expect(seen).toHaveLength(1)
      expect(seen[0]?.body).toMatchObject({ whatsappNews: true })
    })

    it('sends nothing about it when the box stays unchecked: unchecked is never a stop', async () => {
      const { wrapper, router } = await openAsking()
      const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

      await fillAndPlace(wrapper)
      await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))

      expect(seen[0]?.body).not.toHaveProperty('whatsappNews')
    })

    it('never sends it for a store that does not ask, and says nothing of it once the order is made', async () => {
      const { wrapper, router } = await openAsking(false)
      const seen = serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))

      await fillAndPlace(wrapper)
      await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))
      await waitFor(() => expect(say(wrapper)).toContain('feito!'))

      expect(seen[0]?.body).not.toHaveProperty('whatsappNews')
      expect(say(wrapper)).not.toMatch(/novidades|campanha/i)
    })

    it('asks again, unchecked, for the next order', async () => {
      const { wrapper, router } = await openAsking()
      serveOrders(() => HttpResponse.json(placedOrder(), { status: 201 }))
      await wrapper.findAll('label').find((one) => one.text() === box)?.get('input').setValue(true)
      await fillAndPlace(wrapper)
      await waitFor(() => expect(router.currentRoute.value.path).toBe('/pedido-feito'))

      saveCart([mirrorEntry])
      await router.push('/finalizar')
      await waitFor(() => expect(say(wrapper)).toContain(box))

      const checkbox = wrapper.findAll('label').find((one) => one.text() === box)?.get('input')
      expect((checkbox?.element as HTMLInputElement).checked).toBe(false)
    })
  })
})

describe('Pedido feito', () => {
  function keepConfirmation(placed = placedOrder(), extra: { email?: string; signedIn?: boolean } = {}): void {
    sessionStorage.setItem('encomendo:store:altarpm:confirmation', JSON.stringify({ placed, email: extra.email ?? 'ana@example.com', signedIn: extra.signedIn ?? false }))
  }

  function stubClipboard(): ReturnType<typeof vi.fn> {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    return writeText
  }

  it('shows the number, the link with Copiar link, the PIX block, the date and the e-mail notice, after a reload', async () => {
    keepConfirmation()
    serveStore(server)
    const writeText = stubClipboard()
    const { wrapper } = await openStore('/pedido-feito')

    expect(wrapper.get('h2').text()).toBe('Pedido P-0231 feito!')
    expect(say(wrapper)).toContain('Guarde o link do seu pedido para acompanhar.')
    expect(say(wrapper)).toContain('https://altarpm.encomendo.com.br/p/tok_abc123')
    expect(say(wrapper)).toContain('Pague o sinal para confirmar')
    expect(say(wrapper)).toContain('R$ 40,00')
    expect(say(wrapper)).toContain('Chave PIX (Chave aleatória): chave-aleatoria-123')
    expect(say(wrapper)).toContain('Nome: Alta RPM Ltda')
    expect(say(wrapper)).toContain('Pronto até sáb., 12/12/2026, se o sinal for pago hoje.')
    expect(say(wrapper)).toContain('Enviamos a confirmação para ana@example.com.')

    await button(wrapper, 'Copiar link').trigger('click')
    await settle()
    expect(writeText).toHaveBeenCalledWith('https://altarpm.encomendo.com.br/p/tok_abc123')
    expect(say(wrapper)).toContain('Link copiado.')

    await button(wrapper, 'Copiar chave').trigger('click')
    await settle()
    expect(writeText).toHaveBeenLastCalledWith('chave-aleatoria-123')
    expect(say(wrapper)).toContain('Chave copiada.')
  })

  it('opens the store wa.me link for the receipt, and refuses a link that is not wa.me', async () => {
    keepConfirmation()
    serveStore(server)
    const first = await openStore('/pedido-feito')
    expect(link(first.wrapper, 'Enviar o comprovante pelo WhatsApp').attributes('href')).toBe('https://wa.me/5592991234567?text=Segue%20o%20comprovante')
    first.wrapper.unmount()

    keepConfirmation(placedOrder({ whatsappUrl: 'https://evil.example/5592991234567' }))
    const { wrapper } = await openStore('/pedido-feito')
    expect(wrapper.findAll('a').some((a) => a.text() === 'Enviar o comprovante pelo WhatsApp')).toBe(false)
  })

  it('says to agree the payment with the store when there is no PIX key', async () => {
    keepConfirmation(placedOrder({ pix: undefined, confirmationEmail: false }))
    serveStore(server)
    const { wrapper } = await openStore('/pedido-feito')
    // With no PIX key the page first asks for the online payment block; the sentence shows once that read settles.
    await settle()

    expect(say(wrapper)).toContain('Combine o pagamento do sinal com a loja.')
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
    expect(say(wrapper)).not.toContain('Enviamos a confirmação')
  })

  it('invites an anonymous client to enter, and tells a signed in client the order is in Minhas encomendas', async () => {
    keepConfirmation()
    serveStore(server)
    const anonymous = await openStore('/pedido-feito')
    expect(say(anonymous.wrapper)).toContain('Quer ver todos os seus pedidos num lugar só?')
    // Nothing about the order is in the address: a claim intent waits in this tab instead.
    expect(link(anonymous.wrapper, 'Entrar').attributes('href')).toBe('/entrar')
    anonymous.wrapper.unmount()

    keepConfirmation(placedOrder(), { signedIn: true })
    const { wrapper } = await openStore('/pedido-feito')
    expect(say(wrapper)).toContain('Este pedido está em Minhas encomendas.')
    expect(wrapper.findAll('a').some((a) => a.text() === 'Entrar')).toBe(false)
  })

  it('says the order was already made when the answer is a replay with no link', async () => {
    keepConfirmation(placedOrder({ replayed: true, trackingUrl: undefined, confirmationEmail: false }))
    serveStore(server)
    const { wrapper } = await openStore('/pedido-feito')

    expect(say(wrapper)).toContain('Seu pedido P-0231 já foi feito. Peça o link do pedido à loja pelo WhatsApp.')
    expect(say(wrapper)).not.toContain('Guarde o link do seu pedido')
    expect(say(wrapper)).not.toContain('Copiar link')
    // Only the link is missing: the sinal and the PIX key are still there, and "Falar com a loja" shows once.
    expect(say(wrapper)).toContain('Pague o sinal para confirmar')
    expect(say(wrapper)).toContain('Chave PIX (Chave aleatória): chave-aleatoria-123')
    expect(wrapper.get('main').findAll('a').filter((a) => a.text() === 'Falar com a loja')).toHaveLength(1)
  })

  it('shows "Falar com a loja" once on a replay without a PIX key too', async () => {
    keepConfirmation(placedOrder({ replayed: true, trackingUrl: undefined, pix: undefined, confirmationEmail: false }))
    serveStore(server)
    const { wrapper } = await openStore('/pedido-feito')

    expect(say(wrapper)).toContain('Combine o pagamento do sinal com a loja.')
    expect(wrapper.get('main').findAll('a').filter((a) => a.text() === 'Falar com a loja')).toHaveLength(1)
  })

  it('says so when the clipboard refuses', async () => {
    keepConfirmation()
    serveStore(server)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) }, configurable: true })
    const { wrapper } = await openStore('/pedido-feito')

    await button(wrapper, 'Copiar link').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Não foi possível copiar.')
    expect(say(wrapper)).not.toContain('Link copiado.')
  })

  it('goes to the page when nothing was ordered in this tab', async () => {
    serveStore(server)
    const { router } = await openStore('/pedido-feito')

    await waitFor(() => expect(router.currentRoute.value.path).toBe('/'))
  })
})

describe('Acompanhar pedido', () => {
  it('opens /p/{token} from a pasted link or a pasted token', async () => {
    serveStore(server)
    const { wrapper, router } = await openStore('/')
    const box = field(wrapper, 'Tem o link do pedido? Cole aqui.')

    await box.setValue(`${window.location.origin}/p/tok_abc123`)
    await button(wrapper, 'Abrir').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/p/tok_abc123')

    await router.push('/')
    await flushPromises()
    await field(wrapper, 'Tem o link do pedido? Cole aqui.').setValue('tok_xyz789')
    await button(wrapper, 'Abrir').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/p/tok_xyz789')
  })

  it('refuses a link of another store without leaving the box', async () => {
    serveStore(server)
    const { wrapper, router } = await openStore('/')

    await field(wrapper, 'Tem o link do pedido? Cole aqui.').setValue('https://outra.encomendo.com.br/p/tok_abc123')
    await button(wrapper, 'Abrir').trigger('click')
    await flushPromises()

    expect(say(wrapper)).toContain('Não achamos este pedido. Confira o link que a loja enviou.')
    expect(router.currentRoute.value.path).toBe('/')
  })
})

describe('a looser item', () => {
  it('uses the words of the store, never its own', async () => {
    serveStore(server, {
      page: storePage({ words: { item: 'produto', items: 'Produtos', assembly: 'Instalação', fits: null, fitsQuestion: null } }),
      catalog: storeCatalog({ items: [looseItem()] }),
    })
    const { wrapper } = await openStore('/monte')

    expect(say(wrapper)).toContain('Buscar produto')
    expect(say(wrapper)).not.toContain('Buscar peça')
  })
})
