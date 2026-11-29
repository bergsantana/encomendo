import type { Permission, StoreWords } from '@encomendo/api'
import { enableAutoUnmount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { newOrderState, serveOrder } from './features/pedidos/testkit'
import { closeApps, link, openApp } from './testing/app'
import { authSession } from './testing/fixtures'
import { encomendaMontagem, orderAsAdmin, settingsUsing, workflows } from './testing/orders'
import { todayHandler } from './testing/today'
import { genericWords, useWordsStore } from './words'
import { waitFor } from './testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const rights: Permission[] = ['order:read', 'order:write', 'settings:read', 'settings:write']

const generic: StoreWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }
const motos: StoreWords = { item: 'peça', items: 'Peças', assembly: 'Instalação', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }

/** serveWords answers the store's words, and counts how often they were read. */
function serveWords(answer: () => Response | Promise<Response>) {
  const reads = { count: 0 }
  server.use(
    http.get('*/api/v1/admin/store-words', () => {
      reads.count += 1
      return answer()
    }),
  )
  return reads
}

function serveSettings() {
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/status-workflows', () => HttpResponse.json({ items: workflows })),
    http.get('*/api/v1/admin/production/stages', () => HttpResponse.json({ stages: [], version: 0 })),
  )
}

beforeEach(() => {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role: 'owner', permissions: rights }))))
  serveSettings()
})

describe('the store words', () => {
  it('fall back to Genérico while they load, and the screen does not wait for them', async () => {
    let release = () => {}
    const gate = new Promise<void>((resolve) => (release = resolve))
    serveWords(async () => {
      await gate
      return HttpResponse.json(motos)
    })

    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Lista de status'))

    expect(wrapper.text()).toContain('Dias de Montagem')
    release()
    await waitFor(() => expect(wrapper.text()).toContain('Dias de Instalação'))
  })

  it('fall back to Genérico for good when they cannot be read', async () => {
    serveWords(() => new HttpResponse(null, { status: 500 }))

    const { wrapper } = await openApp('/configuracoes')
    await waitFor(() => expect(wrapper.text()).toContain('Lista de status'))
    await flushPromises()

    expect(wrapper.text()).toContain('Dias de Montagem')
    expect(wrapper.text()).not.toContain('Dias de Instalação')
  })

  it('show in Configurações: "Dias de {Montagem}"', async () => {
    serveWords(() => HttpResponse.json(motos))

    const { wrapper } = await openApp('/configuracoes')

    await waitFor(() => expect(wrapper.text()).toContain('Dias de Instalação'))
    expect(wrapper.text()).not.toContain('Dias de Montagem')
  })

  it('show on the order screen, in the deadline timeline', async () => {
    serveWords(() => HttpResponse.json(motos))
    serveOrder(server, newOrderState(orderAsAdmin(encomendaMontagem, 'confirmado')))

    const { wrapper } = await openApp(`/pedidos/${orderAsAdmin().id}`)
    await waitFor(() => expect(wrapper.text()).toContain('P-0231'))

    await waitFor(() => expect(wrapper.text()).toContain('Instalação: '))
    expect(wrapper.text()).not.toContain('Montagem: ')
  })

  it('are read once for the store, not at every screen', async () => {
    const reads = serveWords(() => HttpResponse.json(motos))

    const { wrapper } = await openApp('/hoje')
    await waitFor(() => expect(reads.count).toBe(1))
    await link(wrapper, 'Configurações').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Dias de Instalação'))
    await link(wrapper, 'Hoje').trigger('click')
    await flushPromises()

    expect(reads.count).toBe(1)
  })

  it('stay Genérico for a store whose template is Genérico', async () => {
    serveWords(() => HttpResponse.json(generic))

    const { wrapper } = await openApp('/configuracoes')

    await waitFor(() => expect(wrapper.text()).toContain('Dias de Montagem'))
  })
})

describe('the words store', () => {
  it('starts a store switch from Genérico, so one store never shows the words of another', async () => {
    setActivePinia(createPinia())
    const answers = [motos, generic]
    server.use(http.get('*/api/v1/admin/store-words', () => HttpResponse.json(answers.shift())))
    const store = useWordsStore()

    await store.load('loja-a')
    expect(store.words).toEqual(motos)

    const second = store.load('loja-b')
    expect(store.words).toEqual(genericWords)
    await second
    expect(store.words).toEqual(generic)
  })

  it('does not read again for the same store', async () => {
    setActivePinia(createPinia())
    const reads = serveWords(() => HttpResponse.json(motos))
    const store = useWordsStore()

    await store.load('loja-a')
    await store.load('loja-a')

    expect(reads.count).toBe(1)
  })
})
