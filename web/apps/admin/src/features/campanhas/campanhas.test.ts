import type { CampaignSummary, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { account, admin, owner, problem, results, secondCampaignId, shell, staff, summary, template } from './testkit'

// Anúncios › Campanhas de WhatsApp, the list (ADR 0043, phase 5): the tabs, the
// status filter, one row per campaign with its counts, "Carregar mais", the
// empty state, what is missing at the WhatsApp, and what each role sees.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))
vi.mock('../../shell', () => ({ inAndroidShell: vi.fn(() => false) }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const started = summary({
  id: secondCampaignId,
  name: 'Natal',
  status: 'sent',
  audience: { kind: 'leads', leadStatus: 'talking' },
  results,
  startedAt: '2026-12-02T13:00:00Z',
  finishedAt: '2026-12-02T18:00:00Z',
})

/** serveList answers the campaigns' list by cursor or status; `seen` collects the query of every read. */
function serveList(pages: Record<string, { items: CampaignSummary[]; nextCursor?: string }>, seen: string[] = []) {
  server.use(
    http.get('*/api/v1/admin/campaigns', ({ request }) => {
      const url = new URL(request.url)
      seen.push(url.search)
      const key = url.searchParams.get('cursor') ?? url.searchParams.get('status') ?? ''
      return HttpResponse.json(pages[key] ?? { items: [] })
    }),
    http.get('*/api/v1/admin/message-templates', () => HttpResponse.json({ items: [template()] })),
  )
  return seen
}

async function openList(permissions: Permission[] = owner, options: Parameters<typeof shell>[1] = {}) {
  server.use(...shell(permissions, options))
  const app = await openApp('/anuncios/campanhas')
  await waitFor(() => expect(app.wrapper.find('h1').text()).toBe('Anúncios'))
  await flushPromises()
  return app
}

const rows = (wrapper: VueWrapper) => wrapper.findAll('tbody tr')

describe('the tabs', () => {
  it('Anúncios shows "Anúncios" and "Campanhas de WhatsApp" once the campaigns are on, and the second opens the list', async () => {
    server.use(...shell(owner))
    server.use(http.get('*/api/v1/admin/ads', () => HttpResponse.json({ items: [] })))
    serveList({ '': { items: [] } })
    const { wrapper, router } = await openApp('/anuncios')
    await waitFor(() => expect(wrapper.find('nav[aria-label="Seções de Anúncios"]').exists()).toBe(true))

    const tabs = wrapper.get('nav[aria-label="Seções de Anúncios"]')
    expect(tabs.findAll('a').map((tab) => tab.text())).toEqual(['Anúncios', 'Campanhas de WhatsApp'])
    expect(tabs.get('a[aria-current="page"]').text()).toBe('Anúncios')

    await link(tabs as unknown as VueWrapper, 'Campanhas de WhatsApp').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('campaigns'))
  })

  it('has no tabs while the server has WhatsApp campaigns off', async () => {
    // The default of every test: the account answers 404.
    server.use(...shell(owner, { whatsapp: null }))
    server.use(http.get('*/api/v1/admin/ads', () => HttpResponse.json({ items: [] })))
    const { wrapper } = await openApp('/anuncios')
    await waitFor(() => expect(wrapper.text()).toContain('Nenhum anúncio ainda.'))

    expect(wrapper.find('nav[aria-label="Seções de Anúncios"]').exists()).toBe(false)
  })
})

describe('the list', () => {
  it('shows each campaign with its status, template, audience, counts and date', async () => {
    serveList({ '': { items: [summary(), started] } })
    const { wrapper } = await openList()

    expect(wrapper.get('h1').text()).toBe('Anúncios')
    expect(wrapper.text()).toContain('Mensagens de novidades para quem pediu para receber.')
    expect(rows(wrapper)).toHaveLength(2)
    const draft = rows(wrapper)[0]?.text() ?? ''
    expect(draft).toContain('Verão')
    expect(draft).toContain('Rascunho')
    expect(draft).toContain('Kits de verão')
    expect(draft).toContain('Clientes com pedido nos últimos 90 dias')
    const sent = rows(wrapper)[1]?.text() ?? ''
    expect(sent).toContain('Natal')
    expect(sent).toContain('Enviada')
    expect(sent).toContain('Interessados: Em conversa')
    expect(sent).toContain('11 pessoas · 8 entregues · 5 lidas')
    expect(sent).toContain('02/12/2026')
  })

  it('links a row to its page, and never shows a person', async () => {
    serveList({ '': { items: [started] } })
    const { wrapper } = await openList()

    expect(wrapper.get('tbody a').attributes('href')).toBe(`/anuncios/campanhas/${secondCampaignId}`)
    expect(wrapper.text()).not.toMatch(/\d{2}\) 9\d{4}/)
  })

  it('filters by status and says when nothing has it', async () => {
    const seen = serveList({ '': { items: [summary(), started] }, cancelled: { items: [] } })
    const { wrapper } = await openList()

    await wrapper.get('select').setValue('cancelled')
    await flushPromises()

    expect(seen).toEqual(['?limit=20', '?limit=20&status=cancelled'])
    expect(wrapper.text()).toContain('Nenhuma campanha com este status.')
  })

  it('reads the next page on "Carregar mais"', async () => {
    const seen = serveList({ '': { items: [summary()], nextCursor: 'c2' }, c2: { items: [started] } })
    const { wrapper } = await openList()

    expect(rows(wrapper)).toHaveLength(1)
    await button(wrapper, 'Carregar mais').trigger('click')
    await flushPromises()

    expect(rows(wrapper)).toHaveLength(2)
    expect(seen[1]).toBe('?cursor=c2&limit=20')
    expect(wrapper.findAll('button').some((one) => one.text() === 'Carregar mais')).toBe(false)
  })

  it('says there is none yet, with "Nova campanha" for the Dono, and the filter is hidden', async () => {
    serveList({ '': { items: [] } })
    const { wrapper } = await openList()

    expect(wrapper.text()).toContain('Nenhuma campanha ainda.')
    expect(wrapper.findAll('button').filter((one) => one.text() === 'Nova campanha').length).toBeGreaterThan(0)
    expect(wrapper.find('select').exists()).toBe(false)
  })

  it('offers "Nova campanha" to the Dono and the Admin and opens the form', async () => {
    serveList({ '': { items: [summary()] } })
    const { wrapper, router } = await openList(admin, { role: 'admin' })

    await button(wrapper, 'Nova campanha').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('new-campaign'))
  })

  it('shows the Funcionário the list with no buttons', async () => {
    serveList({ '': { items: [summary()] } })
    const { wrapper } = await openList(staff, { role: 'staff' })

    expect(rows(wrapper)).toHaveLength(1)
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Nova campanha')
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Novo modelo')
  })

  it('keeps the campaigns listed and says to connect the WhatsApp, with the way for the Dono', async () => {
    serveList({ '': { items: [summary()] } })
    const { wrapper } = await openList(owner, { whatsapp: account({ state: 'none' }) })

    expect(wrapper.text()).toContain('Conecte o WhatsApp em Configurações › Anúncios para enviar campanhas.')
    expect(link(wrapper, 'Abrir Configurações').attributes('href')).toBe('/configuracoes#anuncios')
    expect(rows(wrapper)).toHaveLength(1)
    expect(button(wrapper, 'Nova campanha').attributes('disabled')).toBeDefined()
  })

  it('does not send the Admin to Configurações, which is the Dono\'s', async () => {
    serveList({ '': { items: [] } })
    const { wrapper } = await openList(admin, { role: 'admin', whatsapp: account({ state: 'none' }) })

    expect(wrapper.text()).toContain('Conecte o WhatsApp em Configurações › Anúncios para enviar campanhas.')
    expect(wrapper.findAll('a').map((one) => one.text())).not.toContain('Abrir Configurações')
  })

  it('says Meta asked for a new login', async () => {
    serveList({ '': { items: [] } })
    const { wrapper } = await openList(owner, { whatsapp: account({ state: 'needs_reconnect' }) })

    expect(wrapper.text()).toContain('A Meta pediu para conectar o WhatsApp de novo.')
  })

  it('says the campaigns are not available when the server answers 404, and takes the tab away', async () => {
    server.use(...shell(owner))
    server.use(
      http.get('*/api/v1/admin/campaigns/whatsapp/account', () => problem(404, 'not_found', 'Não encontrado')),
      http.get('*/api/v1/admin/campaigns', () => problem(404, 'not_found', 'Não encontrado')),
      http.get('*/api/v1/admin/message-templates', () => problem(404, 'not_found', 'Não encontrado')),
    )
    const { wrapper } = await openApp('/anuncios/campanhas')
    await waitFor(() => expect(wrapper.text()).toContain('As campanhas de WhatsApp não estão disponíveis agora.'))
  })

  it('offers to try again when the list cannot be read', async () => {
    let calls = 0
    server.use(
      ...shell(owner),
      http.get('*/api/v1/admin/campaigns', () => {
        calls += 1
        return calls === 1 ? problem(500, 'internal', 'Erro') : HttpResponse.json({ items: [summary()] })
      }),
      http.get('*/api/v1/admin/message-templates', () => HttpResponse.json({ items: [] })),
    )
    const { wrapper } = await openApp('/anuncios/campanhas')
    await waitFor(() => expect(wrapper.find('[role=alert]').exists()).toBe(true))

    expect(wrapper.get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.')
    await button(wrapper, 'Tentar de novo').trigger('click')
    await flushPromises()
    expect(rows(wrapper)).toHaveLength(1)
  })

  it('marks Anúncios in the menu on the campaigns screens', async () => {
    serveList({ '': { items: [] } })
    const { wrapper } = await openList()

    const current = wrapper.findAll('a.menu-link--active').map((one) => one.text())
    expect(current).toEqual(['Anúncios'])
  })
})
