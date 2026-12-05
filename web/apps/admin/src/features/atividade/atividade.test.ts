import type { AuditEntry, AuditPage, Member, Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { authSession, gate, problem } from '../../testing/fixtures'
import { encomendaMontagem, settingsUsing } from '../../testing/orders'
import { todayHandler } from '../../testing/today'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

// Only the date is faked, so waits and timers keep running. It is 15:00 on the 29th in São Paulo.
beforeAll(() => vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-11-29T18:00:00Z') }))
afterAll(() => vi.useRealTimers())

const audit: Permission[] = ['order:read', 'members:manage', 'audit:read']
const ana: Member = { userId: authSession().user.id, name: 'Ana Souza', email: 'ana@altarpm.com.br', role: 'owner', joinedAt: '2026-11-01T12:00:00Z' }
const bruno: Member = { userId: '0190f3c4-5e1a-7b2c-8d3e-00000000beef', name: 'Bruno Lima', email: 'bruno@example.com', role: 'admin', joinedAt: '2026-11-20T12:00:00Z' }

function entry(overrides: Partial<AuditEntry> = {}): AuditEntry {
  return {
    id: 'e1',
    at: '2026-11-29T17:32:00Z',
    actor: { kind: 'member', userId: ana.userId, name: 'Ana Souza' },
    action: 'changed',
    area: 'pedidos',
    subject: { kind: 'order', id: 'o1', label: 'P-0231' },
    changes: [{ row: 'update', field: 'status', label: 'Situação', kind: 'text', from: 'A comprar', to: 'Comprado' }],
    ...overrides,
  }
}

const first = entry()
const second = entry({
  id: 'e2',
  at: '2026-11-28T20:00:00Z',
  action: 'created',
  area: 'catalogo',
  subject: { kind: 'item', id: 'i1', label: 'Guidão baixo' },
  changes: [
    { row: 'insert', field: 'name', label: 'Nome', kind: 'text', to: 'Guidão baixo' },
    { row: 'insert', field: 'price', label: 'Preço', kind: 'money', to: 30000, currency: 'BRL' },
    { row: 'insert', field: 'note', label: 'Observação', kind: 'text', to: null },
  ],
})
const third = entry({
  id: 'e3',
  at: '2026-11-20T15:00:00Z',
  actor: { kind: 'system' },
  area: 'configuracoes',
  subject: { kind: 'settings' },
  changes: [{ row: 'update', field: 'assembly_days', label: 'Dias de {Montagem}', kind: 'number', from: 3, to: 5 }],
})

function signedInAs(permissions: Permission[], role: 'owner' | 'admin' | 'staff' = 'owner') {
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))
}

/** serveAudit answers every read with the pages in turn, and records the requests. */
function serveAudit(...pages: AuditPage[]): URL[] {
  const seen: URL[] = []
  server.use(
    http.get('*/api/v1/admin/audit', ({ request }) => {
      seen.push(new URL(request.url))
      return HttpResponse.json(pages[Math.min(seen.length - 1, pages.length - 1)] ?? { items: [] })
    }),
  )
  return seen
}

beforeEach(() =>
  server.use(
    todayHandler(),
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settingsUsing(encomendaMontagem))),
    http.get('*/api/v1/admin/members', () => HttpResponse.json({ items: [ana, bruno] })),
  ),
)

async function openActivity() {
  const app = await openApp('/atividade')
  await waitFor(() => expect(app.wrapper.text()).not.toContain('Carregando a atividade'))
  return app
}

const query = (url: URL | undefined) => Object.fromEntries(url?.searchParams ?? [])
const lastQuery = (seen: URL[]) => query(seen[seen.length - 1])

describe('the menu', () => {
  it('shows Atividade after Equipe and before Configurações for who holds audit:read', async () => {
    signedInAs([...audit, 'settings:write'])
    serveAudit({ items: [] })
    const { wrapper } = await openApp('/hoje')

    const names = wrapper.findAll('nav[aria-label="Menu principal"] a.menu-link').map((a) => a.text())
    expect(names.indexOf('Atividade')).toBe(names.indexOf('Equipe') + 1)
    expect(names.indexOf('Configurações')).toBe(names.indexOf('Atividade') + 1)
    expect(link(wrapper, 'Atividade').attributes('href')).toBe('/atividade')
  })

  it('hides Atividade from a role without it, and its address leads to Hoje', async () => {
    signedInAs(['order:read'], 'staff')
    const { wrapper, router } = await openApp('/hoje')
    expect(wrapper.findAll('a').some((a) => a.text() === 'Atividade')).toBe(false)

    await router.push('/atividade')
    await flushPromises()

    expect(router.currentRoute.value.name).toBe('hoje')
  })
})

describe('the Atividade screen', () => {
  it('lists the entries under Hoje, Ontem and the date, with the sentence, the time and the area', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first, second, third] })
    const { wrapper } = await openActivity()

    expect(wrapper.get('h1').text()).toBe('Atividade da loja')
    expect(wrapper.text()).toContain('Quem mudou o quê na loja nos últimos 12 meses.')
    expect(wrapper.findAll('h2').map((h) => h.text())).toEqual(['Hoje', 'Ontem', '20/11/2026'])
    const entries = wrapper.findAll('li.entry').map((li) => li.text())
    expect(entries[0]).toContain('Ana Souza alterou o pedido P-0231')
    expect(entries[0]).toContain('14:32')
    expect(entries[0]).toContain('Pedidos')
    expect(entries[1]).toContain('Ana Souza criou o item Guidão baixo')
    expect(entries[1]).toContain('Catálogo')
    expect(entries[2]).toContain('O sistema alterou as configurações')
    expect(query(seen[0])).toEqual({ limit: '50' })
  })

  it('puts each day on its own sheet and keeps the time first in every entry, as the row reads', async () => {
    signedInAs(audit)
    serveAudit({ items: [first, second, third] })
    const { wrapper } = await openActivity()

    const days = wrapper.findAll('section.enc-section--surface')
    expect(days.map((day) => day.get('h2').text())).toEqual(['Hoje', 'Ontem', '20/11/2026'])
    const row = days[0]?.get('li.entry')
    const parts = Array.from(row?.element.children ?? []).map((child) => child.tagName.toLowerCase() + (child.classList.contains('tag') ? '.tag' : ''))
    expect(parts).toEqual(['time', 'p', 'span.tag', 'button'])
  })

  it('opens the changes of an entry with "Ver alterações", one line per field', async () => {
    signedInAs(audit)
    serveAudit({ items: [first, second] })
    const { wrapper } = await openActivity()
    const [change, creation] = wrapper.findAll('li.entry')
    if (change === undefined || creation === undefined) throw new Error('two entries expected')

    expect(wrapper.text()).not.toContain('Situação: A comprar → Comprado')
    await button(change, 'Ver alterações').trigger('click')
    expect(wrapper.text()).toContain('Situação: A comprar → Comprado')

    await button(creation, 'Ver alterações').trigger('click')
    expect(creation.findAll('ul li').map((li) => li.text())).toEqual(['Nome: Guidão baixo', 'Preço: R$ 300,00', 'Observação: vazio'])
  })

  it('keeps "Ver alterações" a quiet button beside the time and the area, not the row itself', async () => {
    signedInAs(audit)
    serveAudit({ items: [first] })
    const { wrapper } = await openActivity()

    const row = wrapper.get('li.entry')
    const names = row.findAll('button').map((b) => b.text())
    expect(names).toEqual(['Ver alterações'])
    expect(button(row, 'Ver alterações').classes()).toContain('enc-button--quiet')
    expect(button(row, 'Ver alterações').attributes('aria-expanded')).toBe('false')
    expect(row.findAll('a')).toHaveLength(0)
    expect(row.get('time').text()).not.toBe('')
    expect(row.get('.tag').text()).toBe('Pedidos')
  })

  it('puts the store\'s own word in a label with {Montagem}', async () => {
    signedInAs(audit)
    server.use(http.get('*/api/v1/admin/store-words', () => HttpResponse.json({ item: 'peça', items: 'Peças', assembly: 'Instalação', fits: null, fitsQuestion: null })))
    serveAudit({ items: [third] })
    const { wrapper } = await openActivity()

    await waitFor(async () => {
      await button(wrapper.get('li.entry'), 'Ver alterações').trigger('click')
      expect(wrapper.text()).toContain('Dias de Instalação: 3 → 5')
    })
  })

  it('shows what a client typed as text, never as HTML', async () => {
    signedInAs(audit)
    const typed = '<img src=x onerror="alert(1)">'
    serveAudit({
      items: [entry({ actor: { kind: 'client' }, subject: { kind: 'customer', label: typed }, changes: [{ row: 'insert', field: 'notes', label: 'Observação', kind: 'text', to: typed }] })],
    })
    const { wrapper } = await openActivity()
    await button(wrapper.get('li.entry'), 'Ver alterações').trigger('click')

    expect(wrapper.find('li.entry img').exists()).toBe(false)
    expect(wrapper.get('li.entry').text()).toContain(`O cliente alterou o cliente ${typed}`)
    expect(wrapper.get('li.entry').text()).toContain(`Observação: ${typed}`)
  })

  it('names no one for an entry made with no one signed in', async () => {
    signedInAs(audit)
    serveAudit({
      items: [
        entry({ id: 'a1', actor: { kind: 'anonymous' }, action: 'created', subject: { kind: 'membership', label: 'Bruno Lima' } }),
        entry({ id: 'a2', actor: { kind: 'anonymous' }, action: 'created', subject: { kind: 'settings' } }),
      ],
    })
    const { wrapper } = await openActivity()

    const sentences = wrapper.findAll('li.entry p').map((p) => p.text())
    expect(sentences).toEqual(['Bruno Lima entrou na equipe pelo convite.', 'A loja foi criada.'])
  })

  it('says so when nothing changed, and when the filters find nothing', async () => {
    signedInAs(audit)
    serveAudit({ items: [] })
    const { wrapper } = await openActivity()
    expect(wrapper.get('[role=status]').text()).toBe('Nada mudou neste período.')

    await field(wrapper, 'Área').setValue('compras')
    await waitFor(() => expect(wrapper.get('[role=status]').text()).toBe('Nada encontrado com estes filtros.'))
  })

  it('keeps its live region in the page from the start, saying "Carregando a atividade…" while it reads', async () => {
    signedInAs(audit)
    const answer = gate()
    server.use(
      http.get('*/api/v1/admin/audit', async () => {
        await answer.opened
        return HttpResponse.json({ items: [first] })
      }),
    )
    const { wrapper } = await openApp('/atividade')
    expect(wrapper.get('[role=status]').text()).toBe('Carregando a atividade…')

    answer.open()
    await waitFor(() => expect(wrapper.text()).toContain('Ana Souza alterou o pedido P-0231'))
    expect(wrapper.get('[role=status]').text()).toBe('')
  })

  it('reads the next page with the cursor on "Carregar mais", and the button goes with the last page', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first], nextCursor: 'c2' }, { items: [second] })
    const { wrapper } = await openActivity()
    expect(wrapper.findAll('li.entry')).toHaveLength(1)

    await button(wrapper, 'Carregar mais').trigger('click')
    await waitFor(() => expect(wrapper.findAll('li.entry')).toHaveLength(2))

    expect(lastQuery(seen)).toEqual({ cursor: 'c2', limit: '50' })
    expect(wrapper.findAll('button').some((b) => b.text() === 'Carregar mais')).toBe(false)
  })

  it('says why it cannot read, and "Tentar de novo" reads again', async () => {
    signedInAs(audit)
    let fail = true
    server.use(http.get('*/api/v1/admin/audit', () => (fail ? problem(503, 'unavailable', 'Fora do ar') : HttpResponse.json({ items: [first] }))))
    const { wrapper } = await openActivity()
    expect(wrapper.get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.')
    expect(wrapper.text()).not.toContain('Nada mudou')

    fail = false
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Ana Souza alterou o pedido P-0231'))
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it('retries the page that failed on "Tentar de novo", not the list from the start', async () => {
    signedInAs(audit)
    const seen: URL[] = []
    let failSecond = true
    server.use(
      http.get('*/api/v1/admin/audit', ({ request }) => {
        const url = new URL(request.url)
        seen.push(url)
        if (url.searchParams.get('cursor') === null) return HttpResponse.json({ items: [first], nextCursor: 'c2' })
        return failSecond ? problem(503, 'unavailable', 'Fora do ar') : HttpResponse.json({ items: [second] })
      }),
    )
    const { wrapper } = await openActivity()
    await button(wrapper, 'Carregar mais').trigger('click')
    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toBe('O servidor não respondeu. Tente de novo em instantes.'))
    expect(wrapper.findAll('li.entry')).toHaveLength(1)

    failSecond = false
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(wrapper.findAll('li.entry')).toHaveLength(2))

    expect(seen.map((url) => url.searchParams.get('cursor'))).toEqual([null, 'c2', 'c2'])
  })

  it('explains a refused period next to the date fields, not at the top of the page', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [] })
    const { wrapper } = await openActivity()
    server.use(http.get('*/api/v1/admin/audit', () => problem(400, 'invalid', 'Dados inválidos')))

    await field(wrapper, 'De').setValue('2026-11-20')

    const message = 'Confira as datas: "De" não pode ser depois de "Até".'
    await waitFor(() => expect(wrapper.find('.enc-field__error').text()).toBe(message))
    expect(field(wrapper, 'Até').attributes('aria-invalid')).toBe('true')
    expect(wrapper.find('.alert').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('')
    expect(seen).toHaveLength(1)
  })
})

describe('the filters', () => {
  it('offers the areas and the people, the team first', async () => {
    signedInAs(audit)
    serveAudit({ items: [] })
    const { wrapper } = await openActivity()

    const options = (label: string) => field(wrapper, label).findAll('option').map((o) => o.text())
    expect(options('Área')).toEqual(['Todas', 'Pedidos', 'Clientes', 'Catálogo', 'Fornecedores', 'Compras', 'Estoque', 'Produção', 'Página da loja', 'Anúncios', 'Equipe', 'Configurações'])
    expect(options('Pessoa')).toEqual(['Todas', 'Ana Souza', 'Bruno Lima', 'O sistema', 'A página da loja', 'O cliente'])
  })

  it('sends area, a member, a kind of actor and the days, and "Limpar filtros" sends none', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first] })
    const { wrapper } = await openActivity()

    await field(wrapper, 'Área').setValue('compras')
    await waitFor(() => expect(lastQuery(seen)).toEqual({ area: 'compras', limit: '50' }))

    await field(wrapper, 'Pessoa').setValue(`member:${bruno.userId}`)
    await waitFor(() => expect(lastQuery(seen)).toMatchObject({ actorKind: 'member', memberId: bruno.userId }))

    await field(wrapper, 'Pessoa').setValue('client')
    await waitFor(() => expect(lastQuery(seen)).toMatchObject({ actorKind: 'client' }))
    expect(lastQuery(seen)).not.toHaveProperty('memberId')

    await field(wrapper, 'De').setValue('2026-11-01')
    await field(wrapper, 'Até').setValue('2026-11-29')
    await waitFor(() => expect(lastQuery(seen)).toEqual({ area: 'compras', actorKind: 'client', from: '2026-11-01', to: '2026-11-29', limit: '50' }))

    await button(wrapper, 'Limpar filtros').trigger('click')
    await waitFor(() => expect(lastQuery(seen)).toEqual({ limit: '50' }))
  })

  it('still offers the fixed people when the team cannot be read', async () => {
    signedInAs(audit)
    serveAudit({ items: [] })
    server.use(http.get('*/api/v1/admin/members', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openActivity()

    expect(field(wrapper, 'Pessoa').findAll('option').map((o) => o.text())).toEqual(['Todas', 'O sistema', 'A página da loja', 'O cliente'])
  })
})

describe('the phone\'s "Filtros" sheet', () => {
  function sheet(wrapper: VueWrapper) {
    return wrapper.get('[role=dialog]')
  }

  it('applies its choices on "Ver resultados" and counts them on the button', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first] })
    const { wrapper } = await openActivity()
    expect(button(wrapper, 'Filtrar').exists()).toBe(true)

    await button(wrapper, 'Filtrar').trigger('click')
    expect(sheet(wrapper).get('h2').text()).toBe('Filtros')
    await field(sheet(wrapper), 'Área').setValue('estoque')
    await field(sheet(wrapper), 'De').setValue('2026-11-01')
    expect(seen).toHaveLength(1)

    await button(sheet(wrapper), 'Ver resultados').trigger('click')
    await waitFor(() => expect(lastQuery(seen)).toEqual({ area: 'estoque', from: '2026-11-01', limit: '50' }))
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(button(wrapper, 'Filtrar (2)').exists()).toBe(true)
  })

  it('stays open with the message when the period is refused, and closes once it is accepted', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first] })
    const { wrapper } = await openActivity()
    await button(wrapper, 'Filtrar').trigger('click')
    server.use(http.get('*/api/v1/admin/audit', () => problem(400, 'invalid', 'Dados inválidos')))

    await field(sheet(wrapper), 'De').setValue('2026-11-20')
    await button(sheet(wrapper), 'Ver resultados').trigger('click')

    await waitFor(() => expect(sheet(wrapper).find('.enc-field__error').text()).toBe('Confira as datas: "De" não pode ser depois de "Até".'))
    expect(wrapper.find('[role=dialog]').exists()).toBe(true)

    const accepted = serveAudit({ items: [first] })
    await field(sheet(wrapper), 'De').setValue('')
    await button(sheet(wrapper), 'Ver resultados').trigger('click')
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    expect(accepted).toHaveLength(1)
    expect(seen).toHaveLength(1)
  })

  it('drops its choices on "Fechar"', async () => {
    signedInAs(audit)
    const seen = serveAudit({ items: [first] })
    const { wrapper } = await openActivity()

    await button(wrapper, 'Filtrar').trigger('click')
    await field(sheet(wrapper), 'Área').setValue('estoque')
    await button(sheet(wrapper), 'Fechar').trigger('click')

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(seen).toHaveLength(1)
    expect(button(wrapper, 'Filtrar').exists()).toBe(true)
  })
})
