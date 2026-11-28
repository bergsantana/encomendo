import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { button, field, link, openStore, placedOrderKept, problem, say, serveSession, serveStore, settle, signOutEverywhere } from '../../testing/app'
import { clientSessionOf, money, placedOrder, storeTracking } from '../../testing/fixtures'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

interface Claim {
  token: string
  authorization: string | null
}

/** serveTracking answers the tracking read of one token and records each claim with its bearer. */
function serveTracking(tracking = storeTracking(), claim: (token: string) => Response = () => HttpResponse.json({ result: 'claimed' })): Claim[] {
  const claims: Claim[] = []
  serveStore(server)
  server.use(
    http.get('*/api/v1/store/track/:token', () => HttpResponse.json(tracking)),
    http.post('*/api/v1/store/track/:token/claim', ({ params, request }) => {
      const token = String(params.token)
      claims.push({ token, authorization: request.headers.get('Authorization') })
      return claim(token)
    }),
  )
  return claims
}

describe('Acompanhar pedido', () => {
  it('shows the order the way its client sees it: date, pickup, steps, items, payment and the store', async () => {
    serveTracking()
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const text = say(wrapper)
    expect(wrapper.get('h2').text()).toBe('Pedido P-0231')
    expect(text).toContain('Entrega prevista: sáb., 12/12/2026')
    expect(text).toContain('Retirada na loja: Rua das Flores, 10')
    expect(text).toContain('Pedido recebido')
    expect(wrapper.get('[aria-current="step"]').text()).toContain('Em produção')
    expect(wrapper.get('[aria-current="step"]').text()).toContain('Agora')
    expect(text).toContain('2× Espelho retrovisor')
    expect(text).toContain('Cor: Vermelha')
    expect(text).toContain('Em produção')
    expect(text).toContain('A caminho')
    expect(text).toContain('TotalR$ 240,00')
    expect(text).toContain('PagoR$ 120,00')
    expect(text).toContain('FaltaR$ 120,00')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toMatch(/^https:\/\/wa\.me\//)
    expect(text).not.toContain('Pague o sinal')
  })

  it('shows the steps of another store with its own words, and a cancelled order as one step', async () => {
    serveTracking(storeTracking({ steps: [{ label: 'Cancelado', state: 'current' }], cancelled: true, items: [] }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(wrapper.findAll('ol li')).toHaveLength(1)
    expect(wrapper.get('ol').text()).toBe('Cancelado')
    expect(wrapper.text()).not.toContain('Agora')
    expect(wrapper.text()).not.toContain('Entrega prevista')
    expect(wrapper.text()).not.toContain('Retirada na loja')
  })

  it('before the sinal: no date, no word on the items, and the PIX block with the key', async () => {
    serveTracking(
      storeTracking(
        {
          awaitingDeposit: true,
          deliveryDate: undefined,
          items: [{ name: 'Espelho retrovisor', quantity: 1, options: [] }],
          paid: money(0),
          balanceDue: money(24000),
          depositDue: money(12000),
          handover: 'delivery',
          pickupAddress: undefined,
        },
        { pix: { kind: 'random', key: 'chave-aleatoria-123', receiver: 'Alta RPM Ltda' } },
      ),
    )
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const text = say(wrapper)
    expect(text).toContain('Aguardando o sinal. A data é confirmada quando a loja recebe o sinal.')
    expect(text).not.toContain('Entrega prevista')
    expect(text).toContain('Entrega no endereço combinado')
    expect(text).toContain('1× Espelho retrovisor')
    expect(text).not.toContain('A caminho')
    expect(text).toContain('Pague o sinal para confirmar')
    expect(text).toContain('R$ 120,00')
    expect(text).toContain('Chave PIX (Chave aleatória): chave-aleatoria-123')
    expect(text).toContain('Nome: Alta RPM Ltda')
  })

  it('sets no-referrer while the tracking page is open and removes it after', async () => {
    serveTracking()
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()
    expect(document.head.querySelector('meta[name="referrer"]')?.getAttribute('content')).toBe('no-referrer')

    await router.push('/')
    await settle()
    expect(document.head.querySelector('meta[name="referrer"]')).toBeNull()
    expect(wrapper.exists()).toBe(true)
  })

  it('calls an old link "Este link não vale mais", with a way to talk to the store', async () => {
    serveStore(server)
    server.use(http.get('*/api/v1/store/track/:token', () => problem(404, 'tracking_not_found')))
    const { wrapper } = await openStore('/p/tok_old')
    await settle()

    expect(wrapper.text()).toContain('Este link não vale mais. Peça o link novo à loja.')
    expect(wrapper.text()).not.toContain('Não achamos este pedido')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })

  it('calls a link pasted in the store page box "Não achamos este pedido"', async () => {
    serveStore(server)
    server.use(http.get('*/api/v1/store/track/:token', () => problem(404, 'tracking_not_found')))
    const { wrapper } = await openStore('/')

    await field(wrapper, 'Tem o link do pedido? Cole aqui.').setValue('tok_unknown')
    await button(wrapper, 'Abrir').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Não achamos este pedido. Confira o link que a loja enviou.')
    expect(wrapper.text()).not.toContain('Este link não vale mais')
  })

  it('offers to try again when the order cannot be read', async () => {
    serveStore(server)
    let calls = 0
    server.use(
      http.get('*/api/v1/store/track/:token', () => {
        calls += 1
        return calls === 1 ? problem(503, 'unavailable') : HttpResponse.json(storeTracking())
      }),
    )
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()
    expect(wrapper.text()).toContain('O servidor não respondeu. Tente de novo em instantes.')

    await button(wrapper, 'Tentar de novo').trigger('click')
    await settle()
    expect(wrapper.text()).toContain('Pedido P-0231')
  })
})

describe('Adicionar às minhas encomendas', () => {
  it('sends an anonymous client to Entrar and back to this link', async () => {
    serveTracking()
    serveSession(server, null)
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.query.volta).toBe('/p/tok_abc123')
  })

  it('adds the order with the restored session and says so', async () => {
    const claims = serveTracking()
    const session = serveSession(server, clientSessionOf({ accessToken: 'access-restored' }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(session.refreshes).toBe(1)
    expect(claims).toEqual([{ token: 'tok_abc123', authorization: 'Bearer access-restored' }])
    expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Adicionar às minhas encomendas')).toBe(false)
  })

  it('says when the order is already in this account', async () => {
    serveTracking(storeTracking({ linked: true }), () => HttpResponse.json({ result: 'already_yours' }))
    serveSession(server)
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Este pedido já está nas suas encomendas.')
  })

  it('says when the order is in another account, and keeps the button', async () => {
    serveTracking(storeTracking({ linked: true }), () => problem(409, 'claimed_by_other'))
    serveSession(server)
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Este pedido já está em outra conta. Se foi engano, fale com a loja.')
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
  })

  it('says the link no longer works when the claim finds no order', async () => {
    serveTracking(storeTracking(), () => problem(404, 'tracking_not_found'))
    serveSession(server)
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Este link não vale mais. Peça o link novo à loja.')
  })

  it('adds the order at once when Entrar sent the client back to do it', async () => {
    const claims = serveTracking()
    serveSession(server)
    sessionStorage.setItem('encomendo:store:altarpm:claim-next', 'true')
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(claims).toHaveLength(1)
    expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.')
    expect(sessionStorage.getItem('encomendo:store:altarpm:claim-next')).toBeNull()
  })

  it('does not claim after Entrar when the client is still anonymous', async () => {
    const claims = serveTracking()
    serveSession(server, null)
    sessionStorage.setItem('encomendo:store:altarpm:claim-next', 'true')
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    expect(claims).toHaveLength(0)
    expect(button(wrapper, 'Adicionar às minhas encomendas').exists()).toBe(true)
  })
})

describe('Pedido feito after Entrar', () => {
  it('adds the confirmed order with the token of its own link, and says so', async () => {
    const claims: Claim[] = []
    serveStore(server)
    serveSession(server)
    server.use(
      http.post('*/api/v1/store/track/:token/claim', ({ params, request }) => {
        claims.push({ token: String(params.token), authorization: request.headers.get('Authorization') })
        return HttpResponse.json({ result: 'claimed' })
      }),
    )
    placedOrderKept(placedOrder())
    sessionStorage.setItem('encomendo:store:altarpm:claim-next', 'true')
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(claims).toEqual([{ token: 'tok_abc123', authorization: 'Bearer access-1' }])
    expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.')
    expect(wrapper.text()).not.toContain('Quer ver todos os seus pedidos num lugar só?')
  })

  it('shows the refusal when the order is in another account', async () => {
    serveStore(server)
    serveSession(server)
    server.use(http.post('*/api/v1/store/track/:token/claim', () => problem(409, 'claimed_by_other')))
    placedOrderKept(placedOrder())
    sessionStorage.setItem('encomendo:store:altarpm:claim-next', 'true')
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(wrapper.text()).toContain('Este pedido já está em outra conta.')
  })
})
