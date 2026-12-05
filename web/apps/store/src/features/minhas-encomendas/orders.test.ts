import { enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { clientSession } from '../../api'
import { button, buttonNamed, field, link, openStore, problem, say, serveSession, serveStore, settle, signOutEverywhere } from '../../testing/app'
import { clientProfile, clientSessionOf, money, orderSummary, storeTracking } from '../../testing/fixtures'
import { useLoginStore } from '../login/store'
import { logoSrc } from '../tracking/storeLogo'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  sessionStorage.clear()
  signOutEverywhere()
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)

const second = '0190f3c4-5e1a-7b2c-8d3e-0000000000bb'
const otherStore = { name: 'Solar Norte', slug: 'solarnorte' }

/** serveOrders answers Minhas encomendas by cursor and records the bearer of each read. */
function serveOrders(pages: Record<string, { items: ReturnType<typeof orderSummary>[]; nextCursor?: string }>): { reads: { cursor: string | null; authorization: string | null }[] } {
  const reads: { cursor: string | null; authorization: string | null }[] = []
  server.use(
    http.get('*/api/v1/me/orders', ({ request }) => {
      const cursor = new URL(request.url).searchParams.get('cursor')
      reads.push({ cursor, authorization: request.headers.get('Authorization') })
      return HttpResponse.json(pages[cursor ?? ''] ?? { items: [] })
    }),
  )
  return { reads }
}

describe('Minhas encomendas', () => {
  it('sends a client who is not signed in to Entrar, and back here after it', async () => {
    serveStore(server)
    serveSession(server, null)
    const { router } = await openStore('/minhas-encomendas')
    await settle()

    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.query.volta).toBe('/minhas-encomendas')
  })

  it('says the connection failed, and does not send a client who may be signed in to Entrar', async () => {
    serveStore(server)
    server.use(http.post('*/auth/client/refresh', () => problem(503, 'unavailable')))
    const { wrapper, router } = await openStore('/minhas-encomendas')
    await settle()

    expect(router.currentRoute.value.name).toBe('minhas-encomendas')
    expect(wrapper.text()).toContain('Sem conexão com o servidor. Confira a internet e tente de novo.')

    serveOrders({ '': { items: [orderSummary()] } })
    serveSession(server)
    await button(wrapper, 'Tentar de novo').trigger('click')
    await settle()
    expect(wrapper.text()).toContain('P-0231')
  })

  it('lists the cards with the session restored on load: store, number, step, date and what is due', async () => {
    serveStore(server)
    serveSession(server, clientSessionOf({ accessToken: 'access-restored' }))
    const { reads } = serveOrders({
      '': {
        items: [
          orderSummary(),
          orderSummary({ id: second, number: 'P-0232', step: 'Aguardando pagamento', awaitingDeposit: true, deliveryDate: undefined, balanceDue: money(24000) }),
          orderSummary({ id: '0190f3c4-5e1a-7b2c-8d3e-0000000000cc', number: 'P-0233', step: 'Cancelada', cancelled: true, deliveryDate: undefined, balanceDue: money(5000) }),
          orderSummary({ id: '0190f3c4-5e1a-7b2c-8d3e-0000000000dd', number: 'P-0234', step: 'Entregue', deliveryDate: undefined, balanceDue: money(0) }),
        ],
      },
    })
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    expect(reads).toEqual([{ cursor: null, authorization: 'Bearer access-restored' }])
    const cards = wrapper.findAll('a.card').map((card) => say(card))
    expect(cards).toHaveLength(4)
    const [first = '', waiting = '', cancelled = '', delivered = ''] = cards
    expect(first).toContain('Alta RPM')
    expect(first).toContain('P-0231')
    expect(first).toContain('Em produção')
    expect(first).toContain('Entrega prevista sáb., 12/12/2026')
    expect(first).toContain('Falta R$ 120,00')
    expect(waiting).toContain('Aguardando pagamento')
    expect(waiting).toContain('Aguardando o sinal')
    expect(waiting).toContain('Falta R$ 240,00')
    expect(cancelled).toContain('Cancelado')
    expect(cancelled).not.toContain('Falta')
    expect(delivered).not.toContain('Falta')
    expect(wrapper.text()).toContain('Conta: ana@example.com')
    expect(wrapper.text()).not.toContain('Filtrar por loja')
  })

  it.each(['Enviado', 'A caminho de você'])('shows an order in transit on its card as "%s"', async (step) => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary({ step, deliveryDate: undefined, balanceDue: money(0) })] } })
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    const card = say(wrapper.get('a.card'))
    expect(card).toContain(step)
    expect(card).toContain('P-0231')
    expect(card).not.toContain('Falta')
  })

  it('says what to do when there is no order yet', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [] } })
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    expect(wrapper.text()).toContain(
      'Você ainda não tem encomendas aqui. Ao fazer um pedido logado, ou abrir o link de um pedido e tocar em Adicionar às minhas encomendas, ele aparece aqui.',
    )
  })

  it('loads more orders a page at a time', async () => {
    serveStore(server)
    serveSession(server)
    const { reads } = serveOrders({
      '': { items: [orderSummary()], nextCursor: 'c2' },
      c2: { items: [orderSummary({ id: second, number: 'P-0200' })] },
    })
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await button(wrapper, 'Carregar mais').trigger('click')
    await settle()

    expect(reads.map((read) => read.cursor)).toEqual([null, 'c2'])
    expect(wrapper.findAll('a.card')).toHaveLength(2)
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Carregar mais')).toBe(false)
  })

  it('filters by store when the account has orders in more than one', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary(), orderSummary({ id: second, number: 'P-0007', store: otherStore, step: 'Em instalação' })] } })
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    expect(wrapper.findAll('a.card')).toHaveLength(2)
    await button(wrapper, 'Solar Norte').trigger('click')
    expect(wrapper.findAll('a.card')).toHaveLength(1)
    expect(wrapper.get('a.card').text()).toContain('Em instalação')
    expect(button(wrapper, 'Solar Norte').attributes('aria-pressed')).toBe('true')
    await button(wrapper, 'Todas').trigger('click')
    expect(wrapper.findAll('a.card')).toHaveLength(2)
  })

  it('opens the tracking view of an order with its amounts and "Falar com a loja", the way /p/ shows it, even with a PIX key in the answer (never drawn)', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    const reads: (string | null)[] = []
    server.use(
      http.get('*/api/v1/me/orders/:id', ({ request }) => {
        reads.push(request.headers.get('Authorization'))
        return HttpResponse.json(
          storeTracking(
            { awaitingDeposit: true, deliveryDate: undefined, depositDue: money(12000), items: [{ name: 'Espelho retrovisor', quantity: 1, options: [] }] },
            { pix: { kind: 'email', key: 'loja@example.com' } },
          ),
        )
      }),
    )
    const { wrapper, router } = await openStore('/minhas-encomendas')
    await settle()

    await wrapper.get('a.card').trigger('click')
    await settle()

    expect(router.currentRoute.value.name).toBe('minhas-encomenda')
    expect(reads).toEqual(['Bearer access-1'])
    expect(say(wrapper)).toMatch(/Falta\s*R\$ 120,00/)
    expect(say(wrapper)).not.toMatch(/Chave PIX|loja@example.com|Copiar chave|Combine o pagamento/)
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
    expect(wrapper.text()).not.toContain('Adicionar às minhas encomendas')
    expect(link(wrapper, 'Minhas encomendas').exists()).toBe(true)
  })

  it('says to pay on the store\'s link, with no PIX key, when the store takes online payment (payViaLink)', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    server.use(
      http.get('*/api/v1/me/orders/:id', () =>
        HttpResponse.json(storeTracking({ awaitingDeposit: true, deliveryDate: undefined, depositDue: money(12000), items: [{ name: 'Espelho retrovisor', quantity: 1, options: [] }] }, { payViaLink: true })),
      ),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await wrapper.get('a.card').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Pague pelo link do pedido que a loja enviou.')
    expect(say(wrapper)).toContain('Sinal: R$ 120,00')
    expect(say(wrapper)).not.toContain('Chave PIX')
    expect(say(wrapper)).not.toContain('Combine o pagamento do sinal com a loja.')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })

  it('says it for a balance too, once the sinal is paid', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    server.use(http.get('*/api/v1/me/orders/:id', () => HttpResponse.json(storeTracking({ depositDue: money(0), paid: money(12000), balanceDue: money(12000) }, { payViaLink: true }))))
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await wrapper.get('a.card').trigger('click')
    await settle()

    expect(say(wrapper)).toContain('Pague pelo link do pedido que a loja enviou.')
    expect(link(wrapper, 'Falar com a loja').exists()).toBe(true)
  })

  it('shows only the amounts and "Falar com a loja" when the API says nothing of payViaLink (the store takes no online payment)', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    server.use(
      http.get('*/api/v1/me/orders/:id', () =>
        HttpResponse.json(storeTracking({ awaitingDeposit: true, deliveryDate: undefined, depositDue: money(300) }, { pix: { kind: 'email', key: 'loja@example.com' } })),
      ),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await wrapper.get('a.card').trigger('click')
    await settle()

    expect(say(wrapper)).toMatch(/Falta\s*R\$ 120,00/)
    expect(say(wrapper)).not.toMatch(/Chave PIX|loja@example.com|Combine o pagamento/)
    expect(say(wrapper)).not.toContain('Pague pelo link do pedido que a loja enviou.')
    expect(link(wrapper, 'Falar com a loja').attributes('href')).toContain('https://wa.me/')
  })

  it('says an order that is not this account’s was not found', async () => {
    serveStore(server)
    serveSession(server)
    server.use(http.get('*/api/v1/me/orders/:id', () => problem(404, 'not_found')))
    const { wrapper } = await openStore(`/minhas-encomendas/${second}`)
    await settle()

    expect(wrapper.text()).toContain('Não achamos este pedido nas suas encomendas.')
  })

  it('sends a client who is not signed in away from one order, too', async () => {
    serveStore(server)
    serveSession(server, null)
    const { router } = await openStore(`/minhas-encomendas/${second}`)
    await settle()

    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.query.volta).toBe(`/minhas-encomendas/${second}`)
  })

  it('says the connection failed on one order too, and reads it after "Tentar de novo"', async () => {
    serveStore(server)
    server.use(http.post('*/auth/client/refresh', () => problem(503, 'unavailable')))
    const { wrapper, router } = await openStore(`/minhas-encomendas/${second}`)
    await settle()

    expect(router.currentRoute.value.name).toBe('minhas-encomenda')
    expect(wrapper.text()).toContain('Sem conexão com o servidor. Confira a internet e tente de novo.')

    serveSession(server)
    server.use(http.get('*/api/v1/me/orders/:id', () => HttpResponse.json(storeTracking())))
    await button(wrapper, 'Tentar de novo').trigger('click')
    await settle()
    expect(wrapper.text()).toContain('Pedido P-0231')
  })

  it('sends the client to Entrar when the session ends while the list is open', async () => {
    serveStore(server)
    let refreshes = 0
    server.use(
      // The cookie is alive at load and refused the next time: another device signed out.
      http.post('*/auth/client/refresh', () => {
        refreshes += 1
        return refreshes === 1 ? HttpResponse.json(clientSessionOf()) : problem(401, 'unauthenticated')
      }),
      http.get('*/api/v1/me/orders', ({ request }) =>
        new URL(request.url).searchParams.get('cursor') === null ? HttpResponse.json({ items: [orderSummary()], nextCursor: 'c2' }) : problem(401, 'unauthenticated'),
      ),
    )
    const { wrapper, router } = await openStore('/minhas-encomendas')
    await settle()

    await button(wrapper, 'Carregar mais').trigger('click')
    await settle()

    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.query.volta).toBe('/minhas-encomendas')
  })

  it('opens the same screens on the conta host, with no store header', async () => {
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    const { wrapper } = await openStore('/minhas-encomendas', { kind: 'account' })
    await settle()

    expect(wrapper.get('h1').text()).toBe('Encomendo')
    expect(wrapper.get('h2').text()).toBe('Minhas encomendas')
    expect(wrapper.findAll('a.card')).toHaveLength(1)
    expect(wrapper.find('header').exists()).toBe(false)
  })
})

describe('Seu nome', () => {
  it('saves the name with the version of the account the page holds', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [] } })
    const bodies: unknown[] = []
    server.use(
      http.put('*/api/v1/me', async ({ request }) => {
        bodies.push(await request.json())
        return HttpResponse.json(clientProfile({ name: 'Ana Maria', version: 2 }))
      }),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    expect((field(wrapper, 'Seu nome').element as HTMLInputElement).value).toBe('Ana Souza')
    await field(wrapper, 'Seu nome').setValue('  Ana Maria ')
    await button(wrapper, 'Salvar').trigger('click')
    await settle()
    expect(bodies).toEqual([{ name: 'Ana Maria', version: 1 }])
    expect(wrapper.text()).toContain('Nome salvo.')

    // The next save carries the new version.
    await field(wrapper, 'Seu nome').setValue('Ana M.')
    await button(wrapper, 'Salvar').trigger('click')
    await settle()
    expect(bodies[1]).toEqual({ name: 'Ana M.', version: 2 })
  })

  it('stops saying "Nome salvo." as soon as the client types again', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [] } })
    server.use(http.put('*/api/v1/me', () => HttpResponse.json(clientProfile({ name: 'Ana Maria', version: 2 }))))
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()
    await field(wrapper, 'Seu nome').setValue('Ana Maria')
    await button(wrapper, 'Salvar').trigger('click')
    await settle()
    expect(wrapper.text()).toContain('Nome salvo.')

    await field(wrapper, 'Seu nome').setValue('Ana Maria S')

    expect(wrapper.text()).not.toContain('Nome salvo.')
  })

  it('says the name changed elsewhere on a version conflict, and shows the account as it is now', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [] } })
    server.use(
      http.put('*/api/v1/me', () => problem(409, 'version_conflict')),
      http.get('*/api/v1/me', () => HttpResponse.json(clientProfile({ name: 'Ana do celular', version: 5 }))),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await field(wrapper, 'Seu nome').setValue('Ana do computador')
    await button(wrapper, 'Salvar').trigger('click')
    await settle()

    expect(wrapper.text()).toContain('Seu nome foi alterado em outro lugar. Confira e salve de novo.')
    expect((field(wrapper, 'Seu nome').element as HTMLInputElement).value).toBe('Ana do celular')
  })
})

describe('Sair', () => {
  it('ends the session on the server with the access token, drops it here and says so', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    const logouts: (string | null)[] = []
    server.use(
      http.post('*/auth/client/logout', ({ request }) => {
        logouts.push(request.headers.get('Authorization'))
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await button(wrapper, 'Sair').trigger('click')
    await settle()

    expect(logouts).toEqual(['Bearer access-1'])
    expect(clientSession.current()).toBeNull()
    expect(wrapper.text()).toContain('Você saiu da sua conta.')
    expect(wrapper.text()).not.toContain('P-0231')
    expect(wrapper.text()).not.toContain('Conta: ana@example.com')
    expect(link(wrapper, 'Entrar').exists()).toBe(true)
  })

  it('forgets what was typed in Entrar, so the next client on this device finds nothing', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [] } })
    server.use(http.post('*/auth/client/logout', () => new HttpResponse(null, { status: 204 })))
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()
    const login = useLoginStore()
    login.email = 'bia@example.com'
    login.step = 'code'
    login.googleLink = 'link-opaque-1'

    await button(wrapper, 'Sair').trigger('click')
    await settle()

    expect(login.email).toBe('')
    expect(login.step).toBe('email')
    expect(login.googleLink).toBeUndefined()
  })

  it('keeps the client signed in, and says so, when the server cannot be reached', async () => {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    server.use(http.post('*/auth/client/logout', () => problem(503, 'unavailable')))
    const { wrapper } = await openStore('/minhas-encomendas')
    await settle()

    await buttonNamed(wrapper, 'Sair').trigger('click')
    await settle()

    expect(clientSession.current()).not.toBeNull()
    expect(wrapper.text()).toContain('O servidor não respondeu. Tente de novo em instantes.')
    expect(wrapper.text()).not.toContain('Você saiu da sua conta.')
  })
})

describe('Excluir minha conta', () => {
  /** inDialog finds a button of the open dialog by its visible text. */
  function inDialog(wrapper: VueWrapper, name: string) {
    const found = wrapper.get('[role=dialog]').findAll('button').find((candidate) => candidate.text() === name)
    if (found === undefined) throw new Error(`no button ${name} in the dialog`)
    return found
  }

  /** serveDeletion answers DELETE /me and records the bearer of each call. */
  function serveDeletion(answer: () => Response = () => new HttpResponse(null, { status: 204 })) {
    const calls: (string | null)[] = []
    server.use(
      http.delete('*/api/v1/me', ({ request }) => {
        calls.push(request.headers.get('Authorization'))
        return answer()
      }),
    )
    return calls
  }

  async function openOrders() {
    serveStore(server)
    serveSession(server)
    serveOrders({ '': { items: [orderSummary()] } })
    const app = await openStore('/minhas-encomendas')
    await settle()
    return app
  }

  it('sits under "Sair" as a plain button and asks before it deletes anything', async () => {
    const calls = serveDeletion()
    const { wrapper } = await openOrders()
    const labels = wrapper.findAll('button').map((b) => b.text())
    expect(labels.indexOf('Excluir minha conta')).toBe(labels.indexOf('Sair') + 1)

    await button(wrapper, 'Excluir minha conta').trigger('click')

    const dialog = wrapper.get('[role=dialog]')
    expect(dialog.get('h2').text()).toBe('Excluir sua conta?')
    expect(say(dialog)).toContain('Suas encomendas saem desta lista, mas continuam nas lojas. Os links de acompanhamento que você recebeu continuam funcionando. Isso não pode ser desfeito.')
    expect(dialog.findAll('button').map((b) => b.text())).toEqual(['Excluir conta', 'Cancelar'])
    expect(calls).toEqual([])
  })

  it('puts the keyboard on "Cancelar", not on the button that cannot be undone', async () => {
    const { wrapper } = await openOrders()

    await button(wrapper, 'Excluir minha conta').trigger('click')
    await settle()

    expect(document.activeElement).toBe(inDialog(wrapper, 'Cancelar').element)
  })

  it('"Cancelar" closes the dialog and changes nothing', async () => {
    const calls = serveDeletion()
    const { wrapper } = await openOrders()
    await button(wrapper, 'Excluir minha conta').trigger('click')

    await inDialog(wrapper, 'Cancelar').trigger('click')
    await settle()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(calls).toEqual([])
    expect(clientSession.current()).not.toBeNull()
  })

  it('deletes with the client token, signs out, forgets the list and says so on Entrar', async () => {
    const calls = serveDeletion()
    const { wrapper, router } = await openOrders()
    const login = useLoginStore()
    login.email = 'bia@example.com'
    await button(wrapper, 'Excluir minha conta').trigger('click')

    await inDialog(wrapper, 'Excluir conta').trigger('click')
    await settle()

    expect(calls).toEqual(['Bearer access-1'])
    expect(clientSession.current()).toBeNull()
    expect(router.currentRoute.value.name).toBe('entrar')
    expect(router.currentRoute.value.query.volta).toBeUndefined()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('Sua conta foi excluída.')
    expect(wrapper.text()).not.toContain('P-0231')
    expect(login.email).toBe('')
  })

  it('stops saying so once the client asks for a code', async () => {
    serveDeletion()
    const { wrapper } = await openOrders()
    await button(wrapper, 'Excluir minha conta').trigger('click')
    await inDialog(wrapper, 'Excluir conta').trigger('click')
    await settle()
    server.use(http.post('*/auth/client/email-code', () => new HttpResponse(null, { status: 204 })))

    await field(wrapper, 'E-mail').setValue('bia@example.com')
    await wrapper.get('form').trigger('submit')
    await settle()

    expect(wrapper.text()).not.toContain('Sua conta foi excluída.')
  })

  it('keeps the dialog open with the message, and the client signed in, when it fails', async () => {
    serveDeletion(() => problem(503, 'unavailable'))
    const { wrapper, router } = await openOrders()
    await button(wrapper, 'Excluir minha conta').trigger('click')

    await inDialog(wrapper, 'Excluir conta').trigger('click')
    await settle()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Não foi possível excluir a conta. Tente de novo.')
    expect(clientSession.current()).not.toBeNull()
    expect(router.currentRoute.value.name).toBe('minhas-encomendas')
    expect(wrapper.text()).toContain('P-0231')
  })

  it('cannot be cancelled or escaped while the request is in flight, so a late failure is never lost', async () => {
    let release = () => {}
    const answer = new Promise<void>((resolve) => (release = resolve))
    server.use(
      http.delete('*/api/v1/me', async () => {
        await answer
        return problem(503, 'unavailable')
      }),
    )
    const { wrapper } = await openOrders()
    await button(wrapper, 'Excluir minha conta').trigger('click')
    await inDialog(wrapper, 'Excluir conta').trigger('click')

    expect(inDialog(wrapper, 'Cancelar').attributes('disabled')).toBeDefined()
    await wrapper.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    await inDialog(wrapper, 'Cancelar').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(true)

    release()
    await settle()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Não foi possível excluir a conta. Tente de novo.')
    expect(inDialog(wrapper, 'Cancelar').attributes('disabled')).toBeUndefined()
  })

  it('can try again after a failure, and the old message is gone when the dialog is opened anew', async () => {
    let fail = true
    const calls = serveDeletion(() => (fail ? problem(503, 'unavailable') : new HttpResponse(null, { status: 204 })))
    const { wrapper, router } = await openOrders()
    await button(wrapper, 'Excluir minha conta').trigger('click')
    await inDialog(wrapper, 'Excluir conta').trigger('click')
    await settle()

    await inDialog(wrapper, 'Cancelar').trigger('click')
    await button(wrapper, 'Excluir minha conta').trigger('click')
    expect(wrapper.find('[role=dialog] [role=alert]').exists()).toBe(false)

    fail = false
    await inDialog(wrapper, 'Excluir conta').trigger('click')
    await settle()

    expect(calls).toHaveLength(2)
    expect(router.currentRoute.value.name).toBe('entrar')
  })
})

describe('the logo of an order of another store', () => {
  it('is loaded from that store’s own host, since the API sends a path of its own host', () => {
    const logo = { url: '/api/v1/store/photos/abc' }
    expect(logoSrc({ ...otherStore, logo }, 'altarpm')).toBe('http://solarnorte.encomendo.com.br/api/v1/store/photos/abc')
    expect(logoSrc({ ...otherStore, logo }, 'solarnorte')).toBe('/api/v1/store/photos/abc')
    expect(logoSrc({ ...otherStore, logo }, '')).toBe('http://solarnorte.encomendo.com.br/api/v1/store/photos/abc')
  })

  it.each(['xn--altrpm-dua', 'a', 'ALTA', 'alta.evil', 'alta_rpm', '-alta', 'alta--rpm', 'a'.repeat(41)])('is left out for the slug %j, which is no store address', (slug) => {
    expect(logoSrc({ name: 'X', slug, logo: { url: '/api/v1/store/photos/abc' } }, 'altarpm')).toBeUndefined()
  })

  it('is left out when the URL is not a plain path or an https URL', () => {
    expect(logoSrc({ ...otherStore, logo: { url: 'javascript:alert(1)' } }, '')).toBeUndefined()
    expect(logoSrc({ ...otherStore, logo: { url: '//evil.example/x.png' } }, '')).toBeUndefined()
    expect(logoSrc(otherStore, '')).toBeUndefined()
    expect(logoSrc({ ...otherStore, logo: { url: 'https://cdn.example/x.png' } }, '')).toBe('https://cdn.example/x.png')
  })
})
