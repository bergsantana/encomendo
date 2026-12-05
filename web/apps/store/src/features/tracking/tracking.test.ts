import { enableAutoUnmount } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { button, field, link, openStore, placedOrderKept, problem, say, serveSession, serveStore, settle, signOutEverywhere } from '../../testing/app'
import { clientSessionOf, money, placedOrder, storeTracking } from '../../testing/fixtures'
import { waitFor } from '../../testing/waits'
import { claimIntentMinutes, writeClaimIntent } from './claimIntent'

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

  // ADR 0041: a carrier order in transit reads as the store's Enviado step, whatever the store calls it.
  it.each([
    [
      'Enviado',
      [
        { label: 'Pedido recebido', state: 'done' },
        { label: 'Pronto para retirar ou receber', state: 'done' },
        { label: 'Enviado', state: 'current' },
        { label: 'Entregue', state: 'upcoming' },
      ],
    ],
    [
      'A caminho de você',
      [
        { label: 'Recebemos o seu pedido', state: 'done' },
        { label: 'Separado para você', state: 'done' },
        { label: 'A caminho de você', state: 'current' },
        { label: 'Retirado', state: 'upcoming' },
      ],
    ],
  ] as const)('shows an order in transit on the step "%s", marked "Agora", with an icon on every step', async (label, steps) => {
    serveTracking(storeTracking({ steps: [...steps], handover: 'delivery', pickupAddress: undefined }))
    const { wrapper } = await openStore('/p/tok_abc123')
    await settle()

    const current = wrapper.get('[aria-current="step"]')
    expect(current.text()).toContain(label)
    expect(current.text()).toContain('Agora')
    expect(wrapper.findAll('ol li')).toHaveLength(4)
    expect(wrapper.findAll('ol li svg')).toHaveLength(4)
    expect(wrapper.text()).not.toMatch(/Pode atrasar|Atrasada|Custo|Margem|Fornecedor/)
  })

  it('before the sinal on a store that takes no online payment: no date, no word on the items, the amounts and "Falar com a loja", and never a PIX key', async () => {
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
    expect(text).toMatch(/Falta\s*R\$ 240,00/)
    expect(text).not.toMatch(/Chave PIX|chave-aleatoria-123|Alta RPM Ltda|Copiar chave|comprovante|Combine o pagamento|Pague o sinal/)
    expect(wrapper.findAll('a').some((a) => a.text() === 'Falar com a loja')).toBe(true)
  })

  it('sets no-referrer as the tracking page opens, before anything on it can load', async () => {
    serveTracking()
    await openStore('/p/tok_abc123')

    // Set while the screen is set up, so not even a script that loads on mount sends a Referer.
    expect(document.head.querySelector('meta[name="referrer"]')?.getAttribute('content')).toBe('no-referrer')
    expect(document.head.querySelectorAll('meta[name="referrer"]')).toHaveLength(1)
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
  it('sends an anonymous client to Entrar with no token in the URL, and keeps a claim intent in this tab', async () => {
    serveTracking()
    serveSession(server, null)
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.fullPath).toBe('/entrar')
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:claim-intent') ?? 'null')).toMatchObject({ path: '/p/tok_abc123' })
  })

  it('asks again for the session before sending a client to Entrar, and does not send one who could not be asked', async () => {
    serveTracking()
    let asked = 0
    server.use(
      http.post('*/auth/client/refresh', () => {
        asked += 1
        return problem(503, 'unavailable')
      }),
    )
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await settle()

    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()
    expect(asked).toBe(1)

    // The first answer failed, so the next tap asks again before it decides anything.
    await button(wrapper, 'Adicionar às minhas encomendas').trigger('click')
    await settle()

    expect(asked).toBe(2)
    expect(router.currentRoute.value.name).toBe('acompanhar')
    expect(wrapper.text()).toContain('Sem conexão com o servidor. Confira a internet e tente de novo.')
    expect(sessionStorage.getItem('encomendo:store:altarpm:claim-intent')).toBeNull()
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
    writeClaimIntent('altarpm', '/p/tok_abc123')
    const { wrapper } = await openStore('/p/tok_abc123')
    // The claim waits for the session restore and goes over MSW: wait for its result, not a fixed delay.
    await waitFor(() => expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.'))

    expect(claims).toHaveLength(1)
    expect(sessionStorage.getItem('encomendo:store:altarpm:claim-intent')).toBeNull()
    // Focus goes to the way on, so a screen reader and a keyboard both land on the result.
    expect(document.activeElement?.textContent?.trim()).toBe('Ver minhas encomendas')
  })

  it('claims only once for one intent: a second visit to the page asks the client to tap', async () => {
    const claims = serveTracking()
    serveSession(server)
    writeClaimIntent('altarpm', '/p/tok_abc123')
    const { wrapper, router } = await openStore('/p/tok_abc123')
    await waitFor(() => expect(wrapper.text()).toContain('Pedido adicionado às suas encomendas.'))
    await router.push('/')
    await router.push('/p/tok_abc123')
    await waitFor(() => expect(button(wrapper, 'Adicionar às minhas encomendas').exists()).toBe(true))
    await settle()

    expect(claims).toHaveLength(1)
  })

  it('never claims from a volta: /entrar?volta=/p/{token} while signed in only opens the page', async () => {
    const claims = serveTracking()
    serveSession(server)
    const { router } = await openStore('/entrar?volta=/p/tok_abc123')
    await settle()

    expect(router.currentRoute.value.path).toBe('/p/tok_abc123')
    expect(claims).toHaveLength(0)
  })

  it('never claims from an intent for another page, or one older than the time it is good for', async () => {
    const claims = serveTracking()
    serveSession(server)
    writeClaimIntent('altarpm', '/p/tok_other')
    const first = await openStore('/p/tok_abc123')
    await settle()
    expect(claims).toHaveLength(0)
    first.wrapper.unmount()

    sessionStorage.clear()
    writeClaimIntent('altarpm', '/p/tok_abc123', Date.now() - (claimIntentMinutes * 60_000 + 1000))
    await openStore('/p/tok_abc123')
    await settle()
    expect(claims).toHaveLength(0)
    expect(sessionStorage.getItem('encomendo:store:altarpm:claim-intent')).toBeNull()
  })

  it('does not claim after Entrar when the client is still anonymous', async () => {
    const claims = serveTracking()
    serveSession(server, null)
    writeClaimIntent('altarpm', '/p/tok_abc123')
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
    writeClaimIntent('altarpm', '/pedido-feito')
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
    writeClaimIntent('altarpm', '/pedido-feito')
    const { wrapper } = await openStore('/pedido-feito')
    await settle()

    expect(wrapper.text()).toContain('Este pedido já está em outra conta.')
  })

  it('offers Entrar with no token or path in the link, and keeps a claim intent in this tab when it is tapped', async () => {
    serveStore(server)
    serveSession(server, null)
    placedOrderKept(placedOrder())
    const { wrapper, router } = await openStore('/pedido-feito')
    await settle()

    expect(link(wrapper, 'Entrar').attributes('href')).toBe('/entrar')
    await link(wrapper, 'Entrar').trigger('click')
    await settle()

    expect(router.currentRoute.value.fullPath).toBe('/entrar')
    expect(JSON.parse(sessionStorage.getItem('encomendo:store:altarpm:claim-intent') ?? 'null')).toMatchObject({ path: '/pedido-feito' })
  })
})
