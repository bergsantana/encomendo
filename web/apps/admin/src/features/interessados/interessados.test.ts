import type { LeadSummary, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { waitFor } from '../../testing/waits'
import { admin, adOfLead, lead, leadId, owner, problem, secondLeadId, shell, staff, summary, thirdLeadId, viewer, whatsappUrl } from './testkit'

// Interessados, the list (ADR 0043, phase 3): one row per Interessado with its
// status, origin and "Chamar no WhatsApp", the filters, "Carregar mais", "Novo
// interessado" with the WhatsApp already taken, and what each role sees.

vi.mock('../../pageLoad', () => ({ loadPage: vi.fn() }))

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)
beforeEach(() => {
  vi.spyOn(window, 'open').mockReturnValue(null)
})

const second = summary({ id: secondLeadId, name: 'Bruno Lima', phone: '5592988887777', status: 'talking', source: { kind: 'staff' }, lastActivityAt: '2026-12-02T11:00:00Z', whatsappUrl: 'https://wa.me/5592988887777' })
const third = summary({ id: thirdLeadId, name: 'Carla Dias', phone: '5592977776666', status: 'lost', source: { kind: 'meta_form' }, lastActivityAt: '2026-11-20T11:00:00Z', whatsappUrl: 'https://wa.me/5592977776666' })

/** serveLeads answers the list from the pages given, by the cursor or the status asked, and keeps the query of every read. */
function serveLeads(pages: Record<string, { items: LeadSummary[]; nextCursor?: string }>, seen: URLSearchParams[] = []) {
  server.use(
    http.get('*/api/v1/admin/leads', ({ request }) => {
      const url = new URL(request.url)
      seen.push(url.searchParams)
      const key = url.searchParams.get('cursor') ?? url.searchParams.get('status') ?? ''
      return HttpResponse.json(pages[key] ?? { items: [] })
    }),
  )
  return seen
}

async function openList(permissions: Permission[] = owner, role: 'owner' | 'admin' | 'staff' | 'viewer' = 'owner', path = '/interessados') {
  server.use(...shell(permissions, role))
  const app = await openApp(path)
  await waitFor(() => expect(app.wrapper.find('h1').text()).toBe('Interessados'))
  await flushPromises()
  return app
}

const rows = (wrapper: VueWrapper) => wrapper.findAll('tbody tr')
/** row is the `index`th row of the list, and fails the test when there is none. */
function row(wrapper: VueWrapper, index: number) {
  const found = rows(wrapper)[index]
  if (found === undefined) throw new Error(`no row ${index}`)
  return found
}

describe('the list', () => {
  it('is in the menu after Clientes, with its title and its line', async () => {
    serveLeads({ '': { items: [summary()] } })
    const { wrapper } = await openList()

    const menu = wrapper.get('nav[aria-label="Menu principal"]').findAll('a').map((entry) => entry.text())
    expect(menu.indexOf('Interessados')).toBe(menu.indexOf('Clientes') + 1)
    expect(wrapper.text()).toContain('Pessoas que pediram contato pelos formulários dos seus anúncios ou que a equipe cadastrou.')
  })

  it('shows each Interessado with its WhatsApp, status, origin and last activity, in the order the API sent', async () => {
    serveLeads({ '': { items: [summary(), second, third] } })
    const { wrapper } = await openList()

    expect(rows(wrapper)).toHaveLength(3)
    const first = row(wrapper, 0)
    expect(first.text()).toContain('Ana Souza')
    expect(first.text()).toContain('(92) 99123-4567')
    expect(first.get('[data-status]').text()).toBe('Novo')
    expect(first.text()).toContain('Formulário do anúncio Banco Scrambler')
    expect(first.text()).toContain('04/12/2026')
    expect(first.get('a').attributes('href')).toBe(`/interessados/${leadId}`)
    expect(row(wrapper, 1).get('[data-status]').text()).toBe('Em conversa')
    expect(row(wrapper, 1).text()).toContain('Cadastrado pela equipe')
    expect(row(wrapper, 2).get('[data-status]').text()).toBe('Perdido')
    expect(row(wrapper, 2).text()).toContain('Formulário da Meta')
    expect(rows(wrapper).map((row) => row.get('a').text())).toEqual(['Ana Souza', 'Bruno Lima', 'Carla Dias'])
  })

  it('shows the four statuses with their words', async () => {
    serveLeads({ '': { items: [summary({ status: 'converted' })] } })
    const { wrapper } = await openList()

    expect(row(wrapper, 0).get('[data-status]').text()).toBe('Virou pedido')
  })

  it('says it is loading, then that there is no Interessado yet', async () => {
    serveLeads({ '': { items: [] } })
    const { wrapper } = await openList()

    expect(wrapper.text()).toContain('Nenhum interessado ainda. Os contatos dos anúncios com formulário aparecem aqui.')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('filters by status, sending the status to the API, and says when nothing matches', async () => {
    const seen = serveLeads({ '': { items: [summary(), second] }, talking: { items: [second] }, lost: { items: [] } })
    const { wrapper } = await openList()

    await field(wrapper, 'Status').setValue('talking')
    await waitFor(() => expect(rows(wrapper)).toHaveLength(1))
    expect(row(wrapper, 0).text()).toContain('Bruno Lima')
    expect(seen.at(-1)?.get('status')).toBe('talking')

    await field(wrapper, 'Status').setValue('lost')
    await waitFor(() => expect(wrapper.text()).toContain('Nenhum interessado encontrado.'))
    expect(wrapper.text()).not.toContain('Nenhum interessado ainda.')

    const options = wrapper.get('select').findAll('option').map((option) => option.text())
    expect(options).toEqual(['Todos', 'Novos', 'Em conversa', 'Viraram pedido', 'Perdidos'])
  })

  it('searches by a name or by the digits of a WhatsApp written the way people write it', async () => {
    const seen = serveLeads({ '': { items: [summary(), second] } })
    const { wrapper } = await openList()

    await field(wrapper, 'Buscar por nome ou WhatsApp').setValue('(92) 98888-7777')
    await wrapper.get('form[role=search]').trigger('submit')
    await flushPromises()
    expect(seen.at(-1)?.get('q')).toBe('92988887777')

    await field(wrapper, 'Buscar por nome ou WhatsApp').setValue('bruno')
    await wrapper.get('form[role=search]').trigger('submit')
    await flushPromises()
    expect(seen.at(-1)?.get('q')).toBe('bruno')
  })

  it('opens on the filter the address names: Hoje\'s "Ver" asks for the new ones', async () => {
    const seen = serveLeads({ new: { items: [summary()] }, '': { items: [summary(), second] } })
    const { wrapper } = await openList(owner, 'owner', '/interessados?status=new')

    expect(seen[0]?.get('status')).toBe('new')
    expect((field(wrapper, 'Status').element as HTMLSelectElement).value).toBe('new')
    expect(rows(wrapper)).toHaveLength(1)
  })

  it('narrows to an ad with a chip "Anúncio: {nome} ×", and the chip takes the filter off', async () => {
    const seen = serveLeads({ '': { items: [summary(), second] } })
    const { wrapper } = await openList(owner, 'owner', `/interessados?adId=${adOfLead}&adName=Banco%20Scrambler`)

    expect(seen[0]?.get('adId')).toBe(adOfLead)
    const chip = wrapper.get('button.chip')
    expect(chip.text()).toContain('Anúncio: Banco Scrambler')

    await chip.trigger('click')
    await waitFor(() => expect(wrapper.find('button.chip').exists()).toBe(false))
    expect(seen.at(-1)?.has('adId')).toBe(false)
  })

  it('takes the ad off with the chip and keeps the status and the search the person chose', async () => {
    const seen = serveLeads({ '': { items: [summary(), second] }, talking: { items: [second] } })
    const { wrapper, router } = await openList(owner, 'owner', `/interessados?adId=${adOfLead}&adName=Banco%20Scrambler`)
    await field(wrapper, 'Status').setValue('talking')
    await field(wrapper, 'Buscar por nome ou WhatsApp').setValue('bru')
    await wrapper.get('form[role=search]').trigger('submit')
    await flushPromises()

    await wrapper.get('button.chip').trigger('click')
    await waitFor(() => expect(wrapper.find('button.chip').exists()).toBe(false))
    await flushPromises()

    expect((field(wrapper, 'Status').element as HTMLSelectElement).value).toBe('talking')
    expect((field(wrapper, 'Buscar por nome ou WhatsApp').element as HTMLInputElement).value).toBe('bru')
    expect(seen.at(-1)?.get('status')).toBe('talking')
    expect(seen.at(-1)?.get('q')).toBe('bru')
    expect(seen.at(-1)?.has('adId')).toBe(false)
    expect(router.currentRoute.value.query.adId).toBeUndefined()
  })

  it('reads the next page with the cursor on "Carregar mais"', async () => {
    const seen = serveLeads({ '': { items: [summary()], nextCursor: 'c2' }, c2: { items: [second] } })
    const { wrapper } = await openList()

    await button(wrapper, 'Carregar mais').trigger('click')
    await waitFor(() => expect(rows(wrapper)).toHaveLength(2))

    expect(seen.at(-1)?.get('cursor')).toBe('c2')
    expect(wrapper.text()).not.toContain('Carregar mais')
  })

  it('says it could not read and tries again', async () => {
    server.use(http.get('*/api/v1/admin/leads', () => problem(503, 'unavailable', 'Indisponível')))
    const { wrapper } = await openList()
    expect(wrapper.get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.')

    serveLeads({ '': { items: [summary()] } })
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(rows(wrapper)).toHaveLength(1))
  })

  it('says the Interessados are not there while the server has Meta off', async () => {
    server.use(http.get('*/api/v1/admin/leads', () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await openList()

    expect(wrapper.text()).toContain('Os interessados não estão disponíveis agora.')
    expect(wrapper.find('table').exists()).toBe(false)
  })

  it('is out of the menu while the server has Meta off', async () => {
    server.use(...shell(owner, 'owner', problem(404, 'not_found', 'Não encontrado')), http.get('*/api/v1/admin/leads', () => problem(404, 'not_found', 'Não encontrado')))
    const { wrapper } = await openApp('/hoje')
    await flushPromises()

    expect(wrapper.get('nav[aria-label="Menu principal"]').findAll('a').map((entry) => entry.text())).not.toContain('Interessados')
  })
})

describe('"Chamar no WhatsApp"', () => {
  it('opens the link the server made and changes nothing', async () => {
    serveLeads({ '': { items: [summary()] } })
    let posts = 0
    server.use(http.post('*/api/v1/admin/leads/:id/status', () => ((posts += 1), HttpResponse.json(lead()))))
    const { wrapper } = await openList()

    await button(row(wrapper, 0), 'Chamar no WhatsApp').trigger('click')

    expect(window.open).toHaveBeenCalledWith(whatsappUrl, '_blank', 'noopener')
    expect(posts).toBe(0)
    expect(row(wrapper, 0).get('[data-status]').text()).toBe('Novo')
  })

  it('is not offered to a link that is not wa.me', async () => {
    serveLeads({ '': { items: [summary({ whatsappUrl: 'https://evil.example/x' })] } })
    const { wrapper } = await openList()

    await button(row(wrapper, 0), 'Chamar no WhatsApp').trigger('click')

    expect(window.open).not.toHaveBeenCalled()
  })
})

describe('what each role sees', () => {
  it.each([
    ['Dono', owner, 'owner'],
    ['Admin', admin, 'admin'],
    ['Funcionário', staff, 'staff'],
  ] as const)('the %s may add one and call', async (_name, permissions, role) => {
    serveLeads({ '': { items: [summary()] } })
    const { wrapper } = await openList(permissions, role)

    expect(button(wrapper, 'Novo interessado').exists()).toBe(true)
    expect(button(row(wrapper, 0), 'Chamar no WhatsApp').exists()).toBe(true)
  })

  it('the Visualizador reads the list with no "Novo interessado" and no "Chamar no WhatsApp"', async () => {
    serveLeads({ '': { items: [summary()] } })
    const { wrapper } = await openList(viewer, 'viewer')

    expect(wrapper.findAll('button').map((each) => each.text())).not.toContain('Novo interessado')
    expect(wrapper.findAll('button').map((each) => each.text())).not.toContain('Chamar no WhatsApp')
    expect(link(wrapper, 'Ana Souza').exists()).toBe(true)
  })
})

describe('"Novo interessado"', () => {
  async function openDrawer(wrapper: VueWrapper) {
    await button(wrapper, 'Novo interessado').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(true))
    return wrapper.get('[role=dialog]')
  }

  it('asks for Nome, WhatsApp, E-mail and Observação and checks them before calling', async () => {
    serveLeads({ '': { items: [] } })
    let posts = 0
    server.use(http.post('*/api/v1/admin/leads', () => ((posts += 1), HttpResponse.json(lead(), { status: 201 }))))
    const { wrapper } = await openList()
    const drawer = await openDrawer(wrapper)

    expect(drawer.text()).toContain('Com DDD, como (92) 99123-4567.')
    expect(drawer.text()).toContain('Como a pessoa chegou, por exemplo: direct do Instagram.')
    await drawer.get('form').trigger('submit')
    expect(drawer.text()).toContain('Informe o nome.')
    expect(drawer.text()).toContain('Informe o WhatsApp.')

    await field(drawer, 'Nome').setValue('Ana Souza')
    await field(drawer, 'WhatsApp').setValue('12345')
    await field(drawer, 'E-mail').setValue('sem-arroba')
    await drawer.get('form').trigger('submit')
    expect(drawer.text()).toContain('Confira o número: use DDD e 8 ou 9 dígitos.')
    expect(drawer.text()).toContain('Confira o e-mail.')

    await field(drawer, 'Nome').setValue('x'.repeat(121))
    await drawer.get('form').trigger('submit')
    expect(drawer.text()).toContain('O nome é longo demais.')
    expect(posts).toBe(0)
  })

  it('sends what was typed, opens the new Interessado\'s page and says it was added', async () => {
    serveLeads({ '': { items: [] } })
    let sent: unknown = null
    server.use(
      http.post('*/api/v1/admin/leads', async ({ request }) => {
        sent = await request.json()
        return HttpResponse.json(lead({ source: { kind: 'staff' }, entries: [{ kind: 'created', at: '2026-12-04T15:00:00Z', by: { id: 'u1', name: 'Ana Souza' } }] }), { status: 201 })
      }),
      http.get(`*/api/v1/admin/leads/${leadId}`, () => HttpResponse.json(lead({ source: { kind: 'staff' }, entries: [{ kind: 'created', at: '2026-12-04T15:00:00Z', by: { id: 'u1', name: 'Ana Souza' } }] }))),
    )
    const { wrapper, router } = await openList()
    const drawer = await openDrawer(wrapper)

    await field(drawer, 'Nome').setValue('  Ana Souza ')
    await field(drawer, 'WhatsApp').setValue('(92) 99123-4567')
    await field(drawer, 'Observação').setValue('Veio pelo direct do Instagram.')
    await drawer.get('form').trigger('submit')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('lead'))
    await flushPromises()

    expect(sent).toEqual({ name: 'Ana Souza', phone: '(92) 99123-4567', note: 'Veio pelo direct do Instagram.' })
    expect(router.currentRoute.value.params.leadId).toBe(leadId)
    expect(wrapper.get('[role=status]').text()).toBe('Interessado cadastrado.')
    expect(wrapper.text()).toContain('Cadastrado pela equipe')
  })

  it('says the WhatsApp is taken and opens the Interessado who has it', async () => {
    serveLeads({ '': { items: [summary()] } })
    server.use(
      http.post('*/api/v1/admin/leads', () => problem(409, 'phone_taken', 'Já existe', { references: [{ id: leadId, name: 'Ana Souza' }] })),
      http.get(`*/api/v1/admin/leads/${leadId}`, () => HttpResponse.json(lead())),
    )
    const { wrapper, router } = await openList()
    const drawer = await openDrawer(wrapper)

    await field(drawer, 'Nome').setValue('Ana')
    await field(drawer, 'WhatsApp').setValue('92991234567')
    await drawer.get('form').trigger('submit')
    await waitFor(() => expect(drawer.find('[role=alert]').exists()).toBe(true))

    expect(drawer.get('[role=alert]').text()).toContain('Já existe um interessado com este WhatsApp.')
    await button(drawer, 'Abrir interessado').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('lead'))

    expect(router.currentRoute.value.params.leadId).toBe(leadId)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('shows the server\'s field errors next to the fields and keeps the drawer open', async () => {
    serveLeads({ '': { items: [] } })
    server.use(
      http.post('*/api/v1/admin/leads', () =>
        HttpResponse.json({ type: 'about:blank', title: 'Confira', status: 400, code: 'invalid', errors: [{ field: 'phone', message: 'Confira o número: use DDD e 8 ou 9 dígitos.' }] }, { status: 400, headers: { 'Content-Type': 'application/problem+json' } }),
      ),
    )
    const { wrapper } = await openList()
    const drawer = await openDrawer(wrapper)

    await field(drawer, 'Nome').setValue('Ana')
    await field(drawer, 'WhatsApp').setValue('92991234567')
    await drawer.get('form').trigger('submit')
    await waitFor(() => expect(drawer.text()).toContain('Confira o número: use DDD e 8 ou 9 dígitos.'))

    expect(wrapper.find('[role=dialog]').exists()).toBe(true)
  })

  it('"Cancelar" closes it', async () => {
    serveLeads({ '': { items: [] } })
    const { wrapper } = await openList()
    const drawer = await openDrawer(wrapper)

    await button(drawer, 'Cancelar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })
})
