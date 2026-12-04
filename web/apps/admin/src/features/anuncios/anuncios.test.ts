import type { AdSummary, MetaConnection } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { inAndroidShell } from '../../shell'
import { admin, brl, owner, problem, shell, staff, summary } from './testkit'

// Anúncios, the list (ADR 0043): the status filter, one row per ad with its
// spend and the result of its kind, "Carregar mais", the empty state, what is
// missing at Meta, and what each role sees.

vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))
vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => {
  server.resetHandlers()
  vi.mocked(inAndroidShell).mockReturnValue(false)
})
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const second = summary({
  id: '0190f3c4-5e1a-7b2c-8d3e-00000000a002',
  name: 'Conversa Kit',
  kind: 'whatsapp',
  target: { kind: 'kit', id: '0190f3c4-5e1a-7b2c-8d3e-000000000201', name: 'Kit Scrambler CB 500X' },
  status: 'in_review',
  dailyBudget: brl(1500),
  schedule: { start: '2026-12-10' },
  spendToday: brl(0),
  spendTotal: brl(0),
  keyResult: { metric: 'conversations', count: 1 },
  resultsUpdatedAt: '2026-12-04T16:30:00Z',
})

/** serveAds answers the list; `seen` collects the query of every read. */
function serveAds(pages: Record<string, { items: AdSummary[]; nextCursor?: string }>, seen: string[] = []) {
  server.use(
    http.get('*/api/v1/admin/ads', ({ request }) => {
      const url = new URL(request.url)
      seen.push(url.search)
      const key = url.searchParams.get('cursor') ?? url.searchParams.get('status') ?? ''
      return HttpResponse.json(pages[key] ?? { items: [] })
    }),
  )
  return seen
}

async function openList(permissions = owner, options: { role?: 'owner' | 'admin' | 'staff'; connection?: MetaConnection | Response } = {}) {
  server.use(...shell(permissions, options))
  const app = await openApp('/anuncios')
  await waitFor(() => expect(app.wrapper.find('h1').text()).toBe('Anúncios'))
  await flushPromises()
  return app
}

const rows = (wrapper: VueWrapper) => wrapper.findAll('tbody tr')

describe('the list', () => {
  it('shows each ad with its status, budget, dates, both spends and the result of its kind', async () => {
    serveAds({ '': { items: [summary(), second] } })
    const { wrapper } = await openList()

    expect(wrapper.get('h1').text()).toBe('Anúncios')
    expect(wrapper.text()).toContain('Anúncios da loja no Facebook e no Instagram.')
    expect(rows(wrapper)).toHaveLength(2)
    const first = rows(wrapper)[0]?.text().replaceAll('\u00a0', ' ') ?? ''
    expect(first).toContain('Banco Scrambler')
    expect(first).toContain('Banco de couro Scrambler · Visitar a página')
    expect(first).toContain('Ativo')
    expect(first).toContain('R$ 25,00 por dia')
    expect(first).toContain('01/12/2026 a 20/12/2026')
    expect(first).toContain('R$ 18,30')
    expect(first).toContain('R$ 94,50')
    expect(first).toContain('1.234 cliques')
    const other = rows(wrapper)[1]?.text().replaceAll('\u00a0', ' ') ?? ''
    expect(other).toContain('Kit Scrambler CB 500X · Conversar no WhatsApp')
    expect(other).toContain('Em análise')
    expect(other).toContain('Desde 10/12/2026')
    expect(other).toContain('1 conversa')
    expect(link(wrapper, 'Banco Scrambler').attributes('href')).toBe('/anuncios/0190f3c4-5e1a-7b2c-8d3e-00000000a001')
  })

  it('says how many orders came by each ad and their value, counted from the store\'s own orders', async () => {
    serveAds({
      '': {
        items: [
          summary({ orders: 12, ordersValue: brl(345600) }),
          second,
          summary({ id: '0190f3c4-5e1a-7b2c-8d3e-00000000a003', name: 'Um pedido', orders: 1, ordersValue: brl(8000) }),
          summary({ id: '0190f3c4-5e1a-7b2c-8d3e-00000000a004', name: 'Nenhum', orders: 0, ordersValue: brl(0) }),
        ],
      },
    })
    const { wrapper } = await openList()

    expect(wrapper.findAll('thead th').map((cell) => cell.text())).toContain('Pedidos')
    const cell = (row: number) => rows(wrapper)[row]?.find('[data-label="Pedidos"]').text().replaceAll('\u00a0', ' ')
    expect(cell(0)).toBe('12 pedidos · R$ 3.456,00')
    expect(cell(1)).toBe('Nenhum pedido ainda')
    expect(cell(2)).toBe('1 pedido · R$ 80,00')
    expect(cell(3)).toBe('Nenhum pedido ainda')
  })

  it('says when the worker last read Meta, in the store\'s time zone, or that it has not yet', async () => {
    serveAds({ '': { items: [summary(), second] } })
    const { wrapper } = await openList()
    // 16:30 UTC is 12:30 in Manaus: the latest read of the two ads.
    expect(wrapper.text()).toContain('Atualizado às 12:30.')

    server.use(http.get('*/api/v1/admin/ads', () => HttpResponse.json({ items: [{ ...summary(), resultsUpdatedAt: undefined }] })))
    const fresh = await openList()
    expect(fresh.wrapper.text()).toContain('Os resultados aparecem depois da primeira leitura da Meta.')
  })

  it('tells an active ad that has not started yet', async () => {
    serveAds({ '': { items: [summary({ schedule: { start: '2099-01-10' } })] } })
    const { wrapper } = await openList()

    expect(rows(wrapper)[0]?.text()).toContain('Começa em 10/01/2099')
  })

  it('reads again under the status chosen, and offers the six statuses and "Todos"', async () => {
    const seen = serveAds({ '': { items: [summary(), second] }, paused: { items: [summary({ status: 'paused', name: 'Pausado um' })] } })
    const { wrapper } = await openList()

    const filter = wrapper.get('select')
    expect(filter.findAll('option').map((option) => option.text())).toEqual(['Todos', 'Ativos', 'Em análise', 'Pausados', 'Encerrados', 'Recusados', 'Rascunhos'])
    await filter.setValue('paused')
    await flushPromises()

    expect(seen.at(-1)).toContain('status=paused')
    expect(rows(wrapper)).toHaveLength(1)
    expect(rows(wrapper)[0]?.text()).toContain('Pausado um')
    expect(rows(wrapper)[0]?.text()).toContain('Pausado')
  })

  it('says when a filter finds nothing', async () => {
    serveAds({ '': { items: [summary()] }, rejected: { items: [] } })
    const { wrapper } = await openList()

    await wrapper.get('select').setValue('rejected')
    await flushPromises()

    expect(wrapper.text()).toContain('Nenhum anúncio com este status.')
  })

  it('appends the next page with "Carregar mais" and drops the button on the last one', async () => {
    const seen = serveAds({ '': { items: [summary()], nextCursor: 'next-1' }, 'next-1': { items: [second] } })
    const { wrapper } = await openList()
    expect(rows(wrapper)).toHaveLength(1)

    await button(wrapper, 'Carregar mais').trigger('click')
    await flushPromises()

    expect(seen.at(-1)).toContain('cursor=next-1')
    expect(rows(wrapper)).toHaveLength(2)
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Carregar mais')).toBe(false)
  })

  it('says it could not read and tries again', async () => {
    server.use(http.get('*/api/v1/admin/ads', () => problem(503, 'provider_unavailable', 'Indisponível')))
    const { wrapper } = await openList()
    expect(wrapper.get('[role="alert"]').text()).toContain('Não foi possível falar com a Meta agora.')

    serveAds({ '': { items: [summary()] } })
    await button(wrapper, 'Tentar de novo').trigger('click')
    await flushPromises()

    expect(rows(wrapper)).toHaveLength(1)
  })
})

describe('with no ad', () => {
  it('says so and offers "Novo anúncio" to the Dono and the Admin, as the one primary button', async () => {
    serveAds({ '': { items: [] } })
    const { wrapper, router } = await openList(admin, { role: 'admin' })

    expect(wrapper.text()).toContain('Nenhum anúncio ainda.')
    const buttons = wrapper.findAll('button').filter((candidate) => candidate.text() === 'Novo anúncio')
    expect(buttons).toHaveLength(1)
    expect(buttons[0]?.classes()).toContain('enc-button--primary')

    await buttons[0]?.trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('new-ad'))
  })

  it('shows the sentence alone to the Funcionário', async () => {
    serveAds({ '': { items: [] } })
    const { wrapper } = await openList(staff, { role: 'staff' })

    expect(wrapper.text()).toContain('Nenhum anúncio ainda.')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Novo anúncio')).toBe(false)
  })

  it('puts "Novo anúncio" in the header once there are ads', async () => {
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList()

    expect(wrapper.get('.enc-page-header').text()).toContain('Novo anúncio')
    expect(wrapper.findAll('button').filter((candidate) => candidate.text() === 'Novo anúncio')).toHaveLength(1)
  })
})

describe('what is missing at Meta', () => {
  it.each<[string, MetaConnection]>([
    ['not connected', { state: 'none' }],
    ['connected but not picked yet', { state: 'choosing' }],
  ])('asks the Dono to connect in Configurações when %s, and keeps the ads listed', async (_name, connection) => {
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList(owner, { connection })

    const notice = wrapper.get('[aria-label="Conta da Meta"]')
    expect(notice.text()).toContain('Conecte a Meta em Configurações › Anúncios para criar anúncios.')
    expect(link(notice as unknown as VueWrapper, 'Abrir Configurações').attributes('href')).toBe('/configuracoes#anuncios')
    expect(rows(wrapper)).toHaveLength(1)
    expect(button(wrapper, 'Novo anúncio').attributes('disabled')).toBeDefined()
  })

  it('shows the Admin the sentence with no way to connect', async () => {
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList(admin, { role: 'admin', connection: { state: 'none' } })

    const notice = wrapper.get('[aria-label="Conta da Meta"]')
    expect(notice.text()).toContain('Conecte a Meta em Configurações › Anúncios para criar anúncios.')
    expect(notice.findAll('a, button')).toHaveLength(0)
  })

  it('asks the Dono to connect again when Meta asked for a new login, and starts the connection', async () => {
    serveAds({ '': { items: [summary()] } })
    server.use(...shell(owner, { connection: { state: 'needs_reconnect' } }))
    let started = 0
    server.use(
      http.post('*/api/v1/admin/ads/meta/connect', () => {
        started += 1
        return HttpResponse.json({ url: 'about:blank#oauth' })
      }),
    )
    const { wrapper } = await openApp('/anuncios')
    await waitFor(() => expect(wrapper.text()).toContain('A Meta pediu para conectar de novo.'))

    await button(wrapper, 'Conectar a Meta').trigger('click')
    await flushPromises()

    expect(started).toBe(1)
  })

  it('sends the Dono to the browser, not a button, inside the Android app', async () => {
    vi.mocked(inAndroidShell).mockReturnValue(true)
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList(owner, { connection: { state: 'needs_reconnect' } })

    expect(wrapper.text()).toContain('Para conectar a Meta, abra o Encomendo no navegador.')
    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Conectar a Meta')).toBe(false)
  })

  it('says nothing when Meta is connected', async () => {
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList()

    expect(wrapper.find('[aria-label="Conta da Meta"]').exists()).toBe(false)
  })
})

describe('the menu and the roles', () => {
  it('has the Anúncios entry after Página da loja, for every role that reads ads', async () => {
    serveAds({ '': { items: [] } })
    const { wrapper } = await openList(staff, { role: 'staff' })

    const entries = wrapper.findAll('nav[aria-label="Menu principal"] a').map((entry) => entry.text())
    expect(entries).toContain('Anúncios')
    expect(wrapper.get('nav[aria-label="Menu principal"] a[aria-current="page"]').text()).toBe('Anúncios')
  })

  it('has no entry while the server has Meta off (404), and sends a visit to the address home', async () => {
    server.use(...shell(owner, { connection: problem(404, 'not_found', 'Não encontrado') }))
    server.use(http.get('*/api/v1/admin/ads', () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await openApp('/anuncios')
    await waitFor(() => expect(wrapper.text()).toContain('Os anúncios não estão disponíveis agora.'))

    expect(wrapper.findAll('nav[aria-label="Menu principal"] a').map((entry) => entry.text())).not.toContain('Anúncios')
  })

  it('keeps a role without ads:read out of the screen', async () => {
    server.use(...shell(['order:read'], { role: 'staff' }))
    const { wrapper, router } = await openApp('/anuncios')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('hoje')
    expect(wrapper.findAll('nav[aria-label="Menu principal"] a').map((entry) => entry.text())).not.toContain('Anúncios')
  })

  it('leaves "Novo anúncio" to the roles that manage', async () => {
    serveAds({ '': { items: [summary()] } })
    const { wrapper } = await openList(staff, { role: 'staff' })

    expect(wrapper.findAll('button').some((candidate) => candidate.text() === 'Novo anúncio')).toBe(false)
  })
})
