import type { NewsConsentState, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { button, closeApps, openApp } from '../../testing/app'
import { authSession } from '../../testing/fixtures'
import { encomendaMontagem, joao, orderProblem, settingsUsing } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'
import { lead, leadId, owner as leadOwner, shell as leadShell, staff as leadStaff, viewer as leadViewer } from '../interessados/testkit'
import { connectedMeta } from '../settings/ads/testkit'
import { account, consent } from './testkit'

// "Novidades pelo WhatsApp" in a customer's drawer and on an Interessado's page
// (ADR 0043, phase 5): whether the person's WhatsApp receives the store's
// news, where it came from or how it ended, "Marcar que quer receber", "Parar de
// enviar" and "Ver histórico", and what each role sees.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const by = { id: 'u1', name: 'Marta Dias' }
const stopped = (over: Partial<NewsConsentState['history'][number]> = {}): NewsConsentState => ({
  subscribed: false,
  history: [{ source: 'finalizar', givenAt: '2026-12-01T12:00:00Z', closedAt: '2026-12-03T12:00:00Z', closeSource: 'reply_stop', ...over }],
})

/** serveNews answers the aceite of `base` (`customers/{id}` or `leads/{id}`) and records every change. */
function serveNews(base: string, read: NewsConsentState | Response, after: NewsConsentState = consent()) {
  const puts: unknown[] = []
  server.use(
    http.get(`*/api/v1/admin/${base}/whatsapp-news`, () => (read instanceof Response ? read : HttpResponse.json(read))),
    http.put(`*/api/v1/admin/${base}/whatsapp-news`, async ({ request }) => {
      puts.push(await request.json())
      return HttpResponse.json(after)
    }),
  )
  return puts
}

describe('in a customer\'s drawer', () => {
  const customerShell = (permissions: Permission[], role: 'owner' | 'admin' | 'staff' | 'viewer') => [
    todayHandler(),
    http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions: [...permissions, 'ads:read'] }))),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem, { timeZone: 'America/Manaus' }))),
    http.get('*/api/v1/admin/ads/meta/connection', () => HttpResponse.json(connectedMeta)),
    http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json(account())),
    http.get('*/api/v1/admin/customers', () => HttpResponse.json({ items: [] })),
    http.get('*/api/v1/admin/customers/:id', ({ params }) => (params.id === joao.id ? HttpResponse.json(joao) : orderProblem('not_found'))),
    http.get('*/api/v1/admin/orders', () => HttpResponse.json({ items: [] })),
  ]

  async function openCustomer(permissions: Permission[], role: 'owner' | 'admin' | 'staff' | 'viewer') {
    server.use(...customerShell(permissions, role))
    const app = await openApp(`/clientes/${joao.id}`)
    await waitFor(() => expect(app.wrapper.find('[role=dialog]').exists()).toBe(true))
    await waitFor(() => expect(app.wrapper.get('[role=dialog]').text()).toContain('Novidades pelo WhatsApp'))
    await flushPromises()
    return { ...app, drawer: () => app.wrapper.get('[role=dialog]') as unknown as VueWrapper }
  }

  it('says since when it receives and where it came from', async () => {
    serveNews(`customers/${joao.id}`, consent())
    const { drawer } = await openCustomer(['order:read', 'order:write', 'customer:write'], 'staff')

    expect(drawer().text()).toContain('Recebe novidades pelo WhatsApp desde 01/12/2026.')
    expect(drawer().text()).toContain('Marcou ao fazer o pedido P-0231 na página da loja.')
    expect(button(drawer(), 'Parar de enviar').exists()).toBe(true)
    expect(drawer().findAll('button').map((one) => one.text())).not.toContain('Marcar que quer receber')
  })

  it('"Marcar que quer receber" asks first, names the person, marks and says so', async () => {
    const puts = serveNews(`customers/${joao.id}`, { subscribed: false, history: [] }, consent({ history: [{ source: 'staff', givenAt: '2026-12-04T12:00:00Z', givenBy: by }] }))
    const { drawer } = await openCustomer(['order:read', 'order:write', 'customer:write'], 'staff')
    expect(drawer().text()).toContain('Não recebe novidades pelo WhatsApp.')

    await button(drawer(), 'Marcar que quer receber').trigger('click')
    expect(drawer().text()).toContain('Marque só se João pediu para receber novidades da loja pelo WhatsApp.')
    expect(puts).toEqual([])
    await button(drawer(), 'Marcar').trigger('click')
    await flushPromises()

    expect(puts).toEqual([{ subscribed: true }])
    expect(drawer().text()).toContain('Aceite registrado.')
    expect(drawer().text()).toContain('Marcado por Marta Dias a pedido da pessoa.')
  })

  it('"Parar de enviar" asks first and stops it, with "Voltar" changing nothing', async () => {
    const puts = serveNews(`customers/${joao.id}`, consent(), stopped({ source: 'staff', givenBy: by, closeSource: 'staff', closedBy: by }))
    const { drawer } = await openCustomer(['order:read', 'order:write', 'customer:write'], 'staff')

    await button(drawer(), 'Parar de enviar').trigger('click')
    expect(drawer().text()).toContain('Parar de enviar novidades para João? Só volta a receber se pedir de novo.')
    await button(drawer(), 'Voltar').trigger('click')
    expect(puts).toEqual([])
    expect(drawer().text()).toContain('Recebe novidades pelo WhatsApp')

    await button(drawer(), 'Parar de enviar').trigger('click')
    await button(drawer().get('[role=group]') as unknown as VueWrapper, 'Parar de enviar').trigger('click')
    await flushPromises()

    expect(puts).toEqual([{ subscribed: false }])
    expect(drawer().text()).toContain('Envio de novidades parado.')
    expect(drawer().text()).toContain('Não recebe novidades pelo WhatsApp.')
    expect(drawer().text()).toContain('Parou em 03/12/2026: Marta Dias parou o envio a pedido da pessoa.')
  })

  it.each([
    ['reply_stop', 'Parou em 03/12/2026: respondeu Parar no WhatsApp.'],
    ['whatsapp_stop', 'Parou em 03/12/2026: desligou as ofertas da loja no próprio WhatsApp.'],
    ['erased', 'Parou em 03/12/2026: os dados do interessado foram apagados.'],
  ] as const)('says how it ended (%s)', async (closeSource, line) => {
    serveNews(`customers/${joao.id}`, stopped({ closeSource }))
    const { drawer } = await openCustomer(['order:read'], 'viewer')

    expect(drawer().text()).toContain('Não recebe novidades pelo WhatsApp.')
    expect(drawer().text()).toContain(line)
  })

  it('lists every aceite newest first on "Ver histórico"', async () => {
    serveNews(`customers/${joao.id}`, {
      subscribed: true,
      history: [
        { source: 'staff', givenAt: '2026-12-04T12:00:00Z', givenBy: by },
        { source: 'lead_form', givenAt: '2026-11-20T12:00:00Z', closedAt: '2026-11-25T12:00:00Z', closeSource: 'reply_stop' },
      ],
    })
    const { drawer } = await openCustomer(['order:read'], 'viewer')
    expect(drawer().find('ol[aria-label="Histórico das novidades pelo WhatsApp"]').exists()).toBe(false)

    await button(drawer(), 'Ver histórico').trigger('click')

    expect(drawer().findAll('ol[aria-label="Histórico das novidades pelo WhatsApp"] li').map((one) => one.text())).toEqual([
      'Aceitou em 04/12/2026 (Marcado por Marta Dias a pedido da pessoa)',
      'Parou em 25/11/2026 (respondeu Parar no WhatsApp)',
      'Aceitou em 20/11/2026 (Respondeu sim no formulário do anúncio)',
    ])
  })

  it('shows the Visualizador the state and the history without buttons', async () => {
    serveNews(`customers/${joao.id}`, consent())
    const { drawer } = await openCustomer(['order:read'], 'viewer')

    expect(drawer().text()).toContain('Recebe novidades pelo WhatsApp desde 01/12/2026.')
    expect(drawer().findAll('button').map((one) => one.text())).toEqual(['Ver histórico', 'Fechar'])
  })

  it('is not drawn while the server has WhatsApp campaigns off', async () => {
    server.use(...customerShell(['order:read'], 'viewer'))
    server.use(http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json({ type: 'about:blank', title: 'Não encontrado', status: 404, code: 'not_found' }, { status: 404, headers: { 'Content-Type': 'application/problem+json' } })))
    const { wrapper } = await openApp(`/clientes/${joao.id}`)
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    await flushPromises()

    expect(wrapper.get('[role=dialog]').text()).not.toContain('Novidades pelo WhatsApp')
  })

  it('says it could not be read, with a way to try again', async () => {
    let calls = 0
    server.use(
      http.get(`*/api/v1/admin/customers/${joao.id}/whatsapp-news`, () => {
        calls += 1
        return calls === 1 ? HttpResponse.json({ type: 'about:blank', title: 'Erro', status: 500, code: 'internal' }, { status: 500, headers: { 'Content-Type': 'application/problem+json' } }) : HttpResponse.json(consent())
      }),
    )
    const { drawer } = await openCustomer(['order:read'], 'viewer')
    expect(drawer().text()).toContain('O servidor não respondeu. Tente de novo em instantes.')

    await button(drawer(), 'Tentar de novo').trigger('click')
    await flushPromises()
    expect(drawer().text()).toContain('Recebe novidades pelo WhatsApp')
  })
})

describe('on an Interessado\'s page', () => {
  async function openLead(permissions: Permission[], role: 'owner' | 'staff' | 'viewer', body = lead()) {
    server.use(
      ...leadShell(permissions, role),
      http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json(account())),
      http.get(`*/api/v1/admin/leads/${leadId}`, () => HttpResponse.json(body)),
    )
    const app = await openApp(`/interessados/${leadId}`)
    await waitFor(() => expect(app.wrapper.text()).toContain('Novidades pelo WhatsApp'))
    await flushPromises()
    return app
  }

  it('shows the section with the first name of the Interessado and marks the aceite', async () => {
    const puts = serveNews(`leads/${leadId}`, { subscribed: false, history: [] }, consent({ history: [{ source: 'staff', givenAt: '2026-12-04T12:00:00Z', givenBy: by }] }))
    const { wrapper } = await openLead(leadStaff, 'staff')

    await button(wrapper, 'Marcar que quer receber').trigger('click')
    expect(wrapper.text()).toContain('Marque só se Ana pediu para receber novidades da loja pelo WhatsApp.')
    await button(wrapper, 'Marcar').trigger('click')
    await flushPromises()

    expect(puts).toEqual([{ subscribed: true }])
    expect(wrapper.text()).toContain('Aceite registrado.')
  })

  it('shows the answer of the form as the origin', async () => {
    serveNews(`leads/${leadId}`, consent({ history: [{ source: 'lead_form', givenAt: '2026-12-02T12:00:00Z', leadId }] }))
    const { wrapper } = await openLead(leadViewer, 'viewer')

    expect(wrapper.text()).toContain('Recebe novidades pelo WhatsApp desde 02/12/2026.')
    expect(wrapper.text()).toContain('Respondeu sim no formulário do anúncio.')
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Parar de enviar')
  })

  it('"Apagar dados" says the news stop too', async () => {
    serveNews(`leads/${leadId}`, consent())
    const { wrapper } = await openLead(leadOwner, 'owner')

    await button(wrapper, 'Mais ações').trigger('click')
    await button(wrapper.get('.enc-action-menu__panel'), 'Apagar dados').trigger('click')

    expect(wrapper.get('[role=dialog]').text()).toContain('Se recebia novidades pelo WhatsApp, deixa de receber.')
  })

  it('has no aceite section for an erased Interessado, whose page already says so', async () => {
    server.use(...leadShell(leadOwner, 'owner'), http.get('*/api/v1/admin/campaigns/whatsapp/account', () => HttpResponse.json(account())), http.get(`*/api/v1/admin/leads/${leadId}`, () => HttpResponse.json(lead({ anonymized: true, name: undefined, phone: undefined, email: undefined, anonymizedAt: '2026-12-04T12:00:00Z' }))))
    const { wrapper } = await openApp(`/interessados/${leadId}`)
    await waitFor(() => expect(wrapper.text()).toContain('Os dados deste interessado foram apagados'))
    await flushPromises()

    expect(wrapper.text()).not.toContain('Novidades pelo WhatsApp')
  })

  it('says the data were erased when the server says so while the page is open', async () => {
    serveNews(`leads/${leadId}`, HttpResponse.json({ type: 'about:blank', title: 'Apagado', status: 409, code: 'lead_anonymized' }, { status: 409, headers: { 'Content-Type': 'application/problem+json' } }))
    const { wrapper } = await openLead(leadStaff, 'staff')

    expect(wrapper.text()).toContain('Os dados deste interessado foram apagados.')
    expect(wrapper.findAll('button').map((one) => one.text())).not.toContain('Marcar que quer receber')
  })
})
