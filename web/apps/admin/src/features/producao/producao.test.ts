import type { Permission } from '@encomendo/api'
import { type DOMWrapper, enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { closeApps, link, openApp } from '../../testing/app'
import { authSession, gate } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { problem } from '../catalogo/testkit'
import { type Backend, banco, cadeira, estante, mesa, meId, serve, stateOf } from './testkit'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const reader: Permission[] = ['order:read', 'settings:read']
const worker: Permission[] = [...reader, 'production:write']
const manager: Permission[] = [...worker, 'production:assign', 'members:manage', 'catalog:read', 'purchase:write']
const owner: Permission[] = [...manager, 'settings:write']

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** use answers the reads and writes of Produção; `extra` handlers go first, so a test can change one answer. */
function use(backend: Backend = {}, ...extra: Parameters<typeof server.use>) {
  const kit = serve(backend)
  server.use(todayHandler(), ...extra, ...kit.handlers)
  return kit
}

async function openProducao(path = '/producao', ready = 'Mesa de jantar') {
  const app = await openApp(path)
  await waitFor(() => expect(app.wrapper.text()).toContain(ready))
  return app
}

/** card finds the card of a job by its item name. */
function card(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('article').find((article) => article.get('h3').text().endsWith(name))
  if (found === undefined) throw new Error(`no card for ${name}`)
  return found
}

/** action finds a button of a card by what it says: "Iniciar: Mesa de jantar" is `action(wrapper, 'Iniciar', 'Mesa de jantar')`. */
function action(wrapper: VueWrapper, name: string, item: string) {
  return wrapper.get(`button[aria-label="${name}: ${item}"]`)
}

/** press taps a card's button and waits until its move, and the board read that follows, are done (a card's buttons wait while it is busy). */
async function press(wrapper: VueWrapper, name: string, item: string) {
  await action(wrapper, name, item).trigger('click')
  await flushPromises()
  await waitFor(() => expect(wrapper.find('article button[disabled]').exists()).toBe(false))
}

/** Scope is where a helper looks: the whole app, or one card. */
type Scope = Pick<VueWrapper | DOMWrapper<Element>, 'findAll'>

const buttonsOf = (wrapper: Scope) => wrapper.findAll('button').map((b) => b.text())
const column = (wrapper: VueWrapper, title: string) => {
  const found = wrapper.findAll('section.column').find((section) => section.get('h2').text().startsWith(title))
  if (found === undefined) throw new Error(`no column ${title}`)
  return found
}
const plain = (text: string) => text.replace(/\u00a0/g, ' ')
const jobsIn = (wrapper: VueWrapper, title: string) => column(wrapper, title).findAll('h3').map((h) => h.text())

beforeEach(() => {
  signedInAs('admin', manager)
})

describe('the Produção menu entry and route', () => {
  it('sits after Compras and before Catálogo when the store uses Produção', async () => {
    use()
    const { wrapper } = await openApp('/producao')

    await waitFor(() => expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).toContain('Produção'))
    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text()).slice(0, 5)).toEqual(['Hoje', 'Pedidos', 'Compras', 'Produção', 'Catálogo'])
    expect(link(wrapper, 'Produção').attributes('href')).toBe('/producao')
  })

  it('is hidden while the store has Produção off', async () => {
    use({ productionEnabled: false })
    const { wrapper } = await openApp('/hoje')
    await flushPromises()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Produção')
  })

  it('shows for a Funcionário, who moves jobs', async () => {
    signedInAs('staff', worker)
    use()
    const { wrapper } = await openProducao()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).toContain('Produção')
    expect(buttonsOf(card(wrapper, 'Mesa de jantar'))).toEqual(['Iniciar', 'Pegar'])
  })

  it('shows for a Visualizador, who sees the board and no way to move a job', async () => {
    signedInAs('viewer', reader)
    use()
    const { wrapper } = await openProducao()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).toContain('Produção')
    expect(wrapper.findAll('article')).toHaveLength(4)
    expect(wrapper.findAll('article button')).toHaveLength(0)
  })

  it('says Produção is off when the API refuses with production_disabled, and leads to Hoje', async () => {
    use({}, http.get('*/api/v1/admin/production/board', () => problem(409, 'production_disabled', 'Produção desligada')))
    const { wrapper, router } = await openProducao('/producao', 'A Produção própria está desligada nesta loja.')

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Produção')
    expect(wrapper.text()).not.toContain('Mesa de jantar')
    await link(wrapper.get('section.producao'), 'Ir para Hoje').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('hoje')
  })
})

describe('Quadro', () => {
  it('lays out Na fila, each stage and Pronto, each with its count and its jobs', async () => {
    use()
    const { wrapper } = await openProducao()

    expect(wrapper.get('h1').text()).toBe('Produção')
    expect(wrapper.findAll('section.column h2').map((h) => plain(h.text()))).toEqual(['Na fila 1', 'Corte 1', 'Acabamento 1', 'Pronto 1'])
    expect(jobsIn(wrapper, 'Na fila')).toEqual(['2× Mesa de jantar'])
    expect(jobsIn(wrapper, 'Corte')).toEqual(['1× Cadeira'])
    expect(jobsIn(wrapper, 'Acabamento')).toEqual(['1× Estante'])
    expect(jobsIn(wrapper, 'Pronto')).toEqual(['1× Banco'])
    expect(column(wrapper, 'Na fila').text()).toContain('Os trabalhos entram na fila quando o cliente paga o sinal.')
  })

  it('keeps the heading outline whole: h1, an h2 in every column panel, then h3 for the jobs', async () => {
    use()
    const { wrapper } = await openProducao()

    // jsdom applies no media query, so this is the structure both layouts share: the phone only hides
    // each column's h2 visually (the tab names it), it never drops it.
    const levels = wrapper.findAll('h1, h2, h3').map((h) => Number(h.element.tagName.slice(1)))
    expect(levels[0]).toBe(1)
    levels.slice(1).forEach((level, index) => expect(level).toBeLessThanOrEqual((levels[index] ?? 0) + 1))
    for (const panel of wrapper.findAll('section.column[role=tabpanel]')) {
      expect(panel.findAll('h2')).toHaveLength(1)
      expect(panel.get('h2').element).toBe(panel.element.firstElementChild)
    }
  })

  it('shows on each card its item, choices, order, deadline, forecast and responsável', async () => {
    use()
    const { wrapper } = await openProducao()

    const mesaCard = plain(card(wrapper, 'Mesa de jantar').text())
    expect(mesaCard).toContain('2× Mesa de jantar')
    expect(mesaCard).toContain('Cor: Nogueira · Tampo: Vidro')
    expect(mesaCard).toContain('Pedido P-0231')
    expect(mesaCard).toContain('Precisa chegar até 10/12/2026')
    expect(mesaCard).toContain('Previsto: 08/12/2026')
    expect(mesaCard).toContain('Sem responsável')
    expect(plain(card(wrapper, 'Cadeira').text())).toContain('Responsável: Ana Souza')
    expect(link(card(wrapper, 'Cadeira'), 'Pedido P-0232').attributes('href')).toBe(`/pedidos/${cadeira.orderId}`)
  })

  it('marks a late or at-risk card with its icon and word, and the others with nothing', async () => {
    use()
    const { wrapper } = await openProducao()

    const risk = card(wrapper, 'Mesa de jantar').get('.alert-badge')
    expect(risk.text()).toBe('Pode atrasar')
    expect(risk.find('svg').exists()).toBe(true)
    expect(card(wrapper, 'Estante').get('.alert-badge').text()).toBe('Atrasada')
    expect(card(wrapper, 'Cadeira').find('.alert-badge').exists()).toBe(false)
  })

  it('offers the columns as tabs, one selected, for the phone', async () => {
    use()
    const { wrapper } = await openProducao()

    const tabs = wrapper.findAll('[role=tablist][aria-label="Colunas do quadro"] [role=tab]')
    expect(tabs.map((tab) => plain(tab.text()))).toEqual(['Na fila 1', 'Corte 1', 'Acabamento 1', 'Pronto 1'])
    expect(tabs.map((tab) => tab.attributes('aria-selected'))).toEqual(['true', 'false', 'false', 'false'])
    expect(wrapper.findAll('section.column').map((section) => section.attributes('data-selected'))).toEqual(['true', 'false', 'false', 'false'])

    await tabs[2]?.trigger('click')

    expect(wrapper.findAll('[role=tablist][aria-label="Colunas do quadro"] [role=tab]').map((tab) => tab.attributes('aria-selected'))).toEqual(['false', 'false', 'true', 'false'])
    expect(wrapper.findAll('section.column').map((section) => section.attributes('data-selected'))).toEqual(['false', 'false', 'true', 'false'])
    // The tab controls the column it names, which is a tab panel named by its tab.
    const panel = wrapper.findAll('section.column')[2]
    expect(tabs[2]?.attributes('aria-controls')).toBe(panel?.attributes('id'))
    expect(panel?.attributes('role')).toBe('tabpanel')
    expect(panel?.attributes('aria-labelledby')).toBe(tabs[2]?.attributes('id'))
  })

  it('moves between the column tabs with the arrow keys', async () => {
    use()
    const { wrapper } = await openProducao()

    await wrapper.findAll('[role=tablist][aria-label="Colunas do quadro"] [role=tab]')[0]?.trigger('keydown', { key: 'End' })
    expect(wrapper.findAll('section.column').map((section) => section.attributes('data-selected'))).toEqual(['false', 'false', 'false', 'true'])
    await wrapper.findAll('[role=tablist][aria-label="Colunas do quadro"] [role=tab]')[3]?.trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.findAll('section.column').map((section) => section.attributes('data-selected'))).toEqual(['true', 'false', 'false', 'false'])
  })

  it('says there is nothing to produce on an empty board', async () => {
    use({ jobs: [] })
    const { wrapper } = await openProducao('/producao', 'Nada para produzir agora.')

    expect(wrapper.findAll('article')).toHaveLength(0)
  })

  it('waits with "Carregando a produção…"', async () => {
    const reading = gate()
    use({}, http.get('*/api/v1/admin/production/board', async () => {
      await reading.opened
      return HttpResponse.json({ stages: [], queued: [], inStage: [], done: [], truncated: false })
    }))
    const { wrapper } = await openApp('/producao')

    await waitFor(() => expect(wrapper.text()).toContain('Carregando a produção…'))
    reading.open()
    await waitFor(() => expect(wrapper.text()).not.toContain('Carregando a produção…'))
  })

  it('offers "Tentar de novo" when the read fails', async () => {
    use({}, http.get('*/api/v1/admin/production/board', () => new HttpResponse(null, { status: 500 })))
    const { wrapper } = await openApp('/producao')

    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toContain('O servidor não respondeu.'))
    expect(buttonsOf(wrapper)).toContain('Tentar de novo')
  })

  it('shows only the caller\'s jobs with "Minhas", and all again with "Todos"', async () => {
    const kit = use()
    const { wrapper } = await openProducao()
    expect(kit.seen.boards.map((query) => query.get('mine'))).toEqual([null])

    await wrapper.get('input[type=radio][value=mine]').setValue()
    await waitFor(() => expect(wrapper.findAll('article')).toHaveLength(1))

    expect(kit.seen.boards.at(-1)?.get('mine')).toBe('true')
    expect(wrapper.get('article h3').text()).toBe('1× Cadeira')

    await wrapper.get('input[type=radio][value=all]').setValue()
    await waitFor(() => expect(wrapper.findAll('article')).toHaveLength(4))
    expect(kit.seen.boards.at(-1)?.get('mine')).toBeNull()
  })

  it('reads the board again on every visit, so another device\'s moves show', async () => {
    const kit = use()
    const { wrapper, router } = await openProducao()

    await router.push({ name: 'hoje' })
    await flushPromises()
    await router.push({ name: 'production' })
    await waitFor(() => expect(kit.seen.boards).toHaveLength(2))
    expect(wrapper.text()).toContain('Mesa de jantar')
  })
})

describe('the card actions', () => {
  it('offers each column its own moves, with the stage names from the store', async () => {
    use()
    const { wrapper } = await openProducao()

    expect(buttonsOf(card(wrapper, 'Mesa de jantar'))).toEqual(['Iniciar', 'Escolher responsável'])
    expect(buttonsOf(card(wrapper, 'Cadeira'))).toEqual(['Mover para Acabamento', 'Voltar para Na fila', 'Escolher responsável', 'Tirar responsável'])
    expect(buttonsOf(card(wrapper, 'Estante'))).toEqual(['Tudo certo', 'Com defeito', 'Voltar para Corte', 'Escolher responsável'])
    // Pronto keeps its card, with no move.
    expect(buttonsOf(card(wrapper, 'Banco'))).toEqual([])
  })

  it('keeps the main move as the card\'s next step and makes the assignment controls quiet, with an icon', async () => {
    use()
    const { wrapper } = await openProducao()

    const queued = card(wrapper, 'Mesa de jantar')
    expect(queued.get('button.main').classes()).toContain('enc-button--secondary')
    const choose = action(wrapper, 'Escolher responsável', 'Mesa de jantar')
    expect(choose.classes()).toContain('enc-button--quiet')
    expect(choose.get('svg').attributes('aria-hidden')).toBe('true')
    const withAssignee = action(wrapper, 'Tirar responsável', 'Cadeira')
    expect(withAssignee.classes()).toContain('enc-button--quiet')
    expect(withAssignee.get('svg').attributes('aria-hidden')).toBe('true')
    // The other moves keep their weight, and nothing on the card is the screen's primary.
    expect(action(wrapper, 'Com defeito', 'Estante').classes()).toContain('enc-button--secondary')
    expect(action(wrapper, 'Voltar para Corte', 'Estante').classes()).toContain('enc-button--secondary')
    expect(wrapper.findAll('article .enc-button--primary')).toHaveLength(0)
  })

  it('follows a store\'s own stage list, three stages and different names', async () => {
    const [primeira, segunda, terceira] = [
      { id: '0190f3c4-5e1a-7b2c-8d3e-00000000a001', name: 'Lixa' },
      { id: '0190f3c4-5e1a-7b2c-8d3e-00000000a002', name: 'Verniz' },
      { id: '0190f3c4-5e1a-7b2c-8d3e-00000000a003', name: 'Secagem' },
    ]
    use({ stages: [primeira, segunda, terceira], jobs: [{ ...cadeira, stage: segunda }] })
    const { wrapper } = await openProducao('/producao', 'Cadeira')

    expect(wrapper.findAll('section.column h2').map((h) => plain(h.text()))).toEqual(['Na fila 0', 'Lixa 0', 'Verniz 1', 'Secagem 0', 'Pronto 0'])
    expect(buttonsOf(card(wrapper, 'Cadeira')).slice(0, 2)).toEqual(['Mover para Secagem', 'Voltar para Lixa'])
  })

  it('"Iniciar" sends the job version, 0 when there is no job yet, and says where it went', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Iniciar', 'Mesa de jantar')

    expect(kit.seen.moves).toEqual([{ route: 'start', id: mesa.orderItemId, body: { version: 0 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Mesa de jantar em Corte.')
    // The board was read again: the job is in its new column.
    expect(jobsIn(wrapper, 'Na fila')).toEqual([])
    expect(jobsIn(wrapper, 'Corte')).toEqual(['2× Mesa de jantar', '1× Cadeira'])
  })

  it('"Mover para" goes to the next stage and "Voltar para" to the one before', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Mover para Acabamento', 'Cadeira')
    expect(kit.seen.moves.at(-1)).toEqual({ route: 'next-stage', id: cadeira.orderItemId, body: { version: 3 } })
    expect(wrapper.get('[role=status]').text()).toBe('Cadeira em Acabamento.')
    expect(jobsIn(wrapper, 'Acabamento')).toContain('1× Cadeira')

    await press(wrapper, 'Voltar para Corte', 'Cadeira')
    expect(kit.seen.moves.at(-1)).toEqual({ route: 'previous-stage', id: cadeira.orderItemId, body: { version: 4 } })
    expect(wrapper.get('[role=status]').text()).toBe('Cadeira voltou para Corte.')
    expect(jobsIn(wrapper, 'Corte')).toEqual(['1× Cadeira'])
  })

  it('"Voltar para Na fila" from the first stage puts the job back in the queue', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Voltar para Na fila', 'Cadeira')

    expect(kit.seen.moves.at(-1)?.route).toBe('previous-stage')
    expect(wrapper.get('[role=status]').text()).toBe('Cadeira voltou para Na fila.')
    expect(jobsIn(wrapper, 'Na fila')).toContain('1× Cadeira')
  })

  it('"Tudo certo" at the last stage sends the job to Pronto', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Tudo certo', 'Estante')

    expect(kit.seen.moves).toEqual([{ route: 'finish', id: estante.orderItemId, body: { check: 'ok', version: 2 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Estante pronto.')
    expect(jobsIn(wrapper, 'Pronto')).toContain('1× Estante')
  })

  it('keeps a card\'s buttons waiting while its move is on its way', async () => {
    const answering = gate()
    use({}, http.post('*/api/v1/admin/production/jobs/:id/start', async () => {
      await answering.opened
      return HttpResponse.json(stateOf({ ...mesa, state: 'in_stage', stage: { id: 'x', name: 'Corte' }, version: 1 }))
    }))
    const { wrapper } = await openProducao()

    await action(wrapper, 'Iniciar', 'Mesa de jantar').trigger('click')
    await flushPromises()
    expect(action(wrapper, 'Iniciar', 'Mesa de jantar').attributes('disabled')).toBeDefined()
    expect(action(wrapper, 'Mover para Acabamento', 'Cadeira').attributes('disabled')).toBeUndefined()

    answering.open()
    await flushPromises()
  })
})

describe('"Com defeito"', () => {
  async function openDefect() {
    const kit = use()
    const app = await openProducao()
    await action(app.wrapper, 'Com defeito', 'Estante').trigger('click')
    await flushPromises()
    return { ...app, kit }
  }

  it('asks "O que houve?" in a sheet, with "Voltar para {primeira etapa}"', async () => {
    const { wrapper } = await openDefect()

    const sheet = wrapper.get('[role=dialog]')
    expect(sheet.text()).toContain('O que houve?')
    expect(sheet.get('textarea').attributes('id')).toBeDefined()
    expect(sheet.findAll('button').map((b) => b.text())).toEqual(['Voltar para Corte', 'Cancelar'])
  })

  it('needs the note: without it nothing is sent', async () => {
    const { wrapper, kit } = await openDefect()

    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(wrapper.get('[role=dialog] [role=alert]').text()).toBe('Conte o que houve com Estante.')
    expect(kit.seen.moves).toEqual([])
    // Spaces are no note.
    await wrapper.get('[role=dialog] textarea').setValue('   ')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()
    expect(kit.seen.moves).toEqual([])
  })

  it('sends the job back to the first stage with the note, and says so', async () => {
    const { wrapper, kit } = await openDefect()

    await wrapper.get('[role=dialog] textarea').setValue('  Rachou na lixa ')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    expect(kit.seen.moves).toEqual([{ route: 'finish', id: estante.orderItemId, body: { check: 'defective', note: 'Rachou na lixa', version: 2 } }])
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    expect(wrapper.get('[role=status]').text()).toBe('Estante voltou para Corte.')
    expect(jobsIn(wrapper, 'Corte')).toContain('1× Estante')
  })

  it('"Cancelar" closes the sheet and sends nothing', async () => {
    const { wrapper, kit } = await openDefect()

    await wrapper.get('[role=dialog]').findAll('button').find((b) => b.text() === 'Cancelar')?.trigger('click')
    await flushPromises()

    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(kit.seen.moves).toEqual([])
  })

  it('keeps the sheet open and says what the API refused', async () => {
    const { wrapper } = await openDefect()
    server.use(http.post('*/api/v1/admin/production/jobs/:id/finish', () => problem(409, 'version_conflict', 'x')))

    await wrapper.get('[role=dialog] textarea').setValue('Rachou')
    await wrapper.get('[role=dialog] form').trigger('submit')
    await flushPromises()

    const alert = wrapper.get('[role=dialog] [role=alert]')
    expect(alert.text()).toContain('Outra pessoa mexeu neste trabalho. Recarregue para ver a versão atual.')
    await alert.element.parentElement?.querySelector('button')?.click()
    await flushPromises()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })
})

describe('refusals of a move', () => {
  it('says someone moved the job first, and "Recarregar" reads the board again', async () => {
    const kit = use()
    const { wrapper } = await openProducao()
    // Another device moved it: the board we hold is out of date.
    const moved = kit.jobs.find((each) => each.orderItemId === cadeira.orderItemId)
    if (moved === undefined) throw new Error('no job')
    Object.assign(moved, { stage: { id: '0190f3c4-5e1a-7b2c-8d3e-000000009002', name: 'Acabamento' }, version: 4 })

    await press(wrapper, 'Mover para Acabamento', 'Cadeira')

    expect(wrapper.get('[role=alert]').text()).toContain('Outra pessoa mexeu neste trabalho. Recarregue para ver a versão atual.')
    expect(jobsIn(wrapper, 'Corte')).toEqual(['1× Cadeira'])
    const readsBefore = kit.seen.boards.length

    await wrapper.findAll('button').find((b) => b.text() === 'Recarregar')?.trigger('click')
    await flushPromises()

    expect(kit.seen.boards).toHaveLength(readsBefore + 1)
    expect(jobsIn(wrapper, 'Acabamento')).toContain('1× Cadeira')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })

  it.each([
    ['invalid_item_move', 'Este trabalho não está mais onde estava. Recarregue para ver a versão atual.'],
    ['last_stage', 'Este trabalho não está mais onde estava. Recarregue para ver a versão atual.'],
    ['order_closed', 'O pedido deste trabalho foi entregue ou cancelado. Recarregue para ver a situação atual.'],
  ])('says what %s means and offers "Recarregar"', async (code, text) => {
    use({}, http.post('*/api/v1/admin/production/jobs/:id/next-stage', () => problem(409, code, 'x')))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Mover para Acabamento', 'Cadeira')

    expect(wrapper.get('[role=alert]').text()).toContain(text)
    expect(wrapper.findAll('button').some((b) => b.text() === 'Recarregar')).toBe(true)
  })

  it('says not_last_stage the same way when "Tudo certo" came too early', async () => {
    use({}, http.post('*/api/v1/admin/production/jobs/:id/finish', () => problem(409, 'not_last_stage', 'x')))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Tudo certo', 'Estante')

    expect(wrapper.get('[role=alert]').text()).toContain('Este trabalho não está mais onde estava.')
  })

  it('goes to the Produção-off screen when a move answers production_disabled', async () => {
    use({}, http.post('*/api/v1/admin/production/jobs/:id/start', () => problem(409, 'production_disabled', 'x')))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Iniciar', 'Mesa de jantar')

    expect(wrapper.text()).toContain('A Produção própria está desligada nesta loja.')
    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Produção')
  })

  it('forgets the refusal when the next move goes through', async () => {
    const kit = use()
    kit.jobs.forEach((each) => { if (each.orderItemId === mesa.orderItemId) each.version = 9 })
    const { wrapper } = await openProducao()
    server.use(http.post('*/api/v1/admin/production/jobs/:id/start', () => problem(409, 'version_conflict', 'x'), { once: true }))

    await press(wrapper, 'Iniciar', 'Mesa de jantar')
    expect(wrapper.find('[role=alert]').exists()).toBe(true)

    await press(wrapper, 'Mover para Acabamento', 'Cadeira')
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('the responsável', () => {
  it('lets the Dono and the Admin choose from the team, without the Visualizador', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Escolher responsável', 'Mesa de jantar')

    const sheet = wrapper.get('[role=dialog]')
    expect(sheet.get('h2').text()).toBe('Escolher responsável')
    expect(sheet.findAll('ul[aria-label=Equipe] button').map((b) => plain(b.text()))).toEqual(['Ana SouzaDono', 'Bruno LimaFuncionário', 'Dora ReisAdmin'])

    await sheet.findAll('ul button')[1]?.trigger('click')
    await flushPromises()

    expect(kit.seen.moves).toEqual([{ route: 'assignee', id: mesa.orderItemId, body: { userId: '0190f3c4-5e1a-7b2c-8d3e-000000006002', version: 0 } }])
    await waitFor(() => expect(wrapper.find('[role=dialog]').exists()).toBe(false))
    expect(wrapper.get('[role=status]').text()).toBe('Bruno Lima é o responsável por Mesa de jantar.')
    expect(plain(card(wrapper, 'Mesa de jantar').text())).toContain('Responsável: Bruno Lima')
  })

  it('"Tirar responsável" sends no one and says so', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await press(wrapper, 'Tirar responsável', 'Cadeira')

    expect(kit.seen.moves).toEqual([{ route: 'assignee', id: cadeira.orderItemId, body: { userId: null, version: 3 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Cadeira ficou sem responsável.')
    expect(plain(card(wrapper, 'Cadeira').text())).toContain('Sem responsável')
    expect(buttonsOf(card(wrapper, 'Cadeira'))).not.toContain('Tirar responsável')
  })

  it('shows no "Tirar responsável" on a card with no one, and no Pegar or Largar to the Dono', async () => {
    use()
    const { wrapper } = await openProducao()

    expect(buttonsOf(card(wrapper, 'Mesa de jantar'))).not.toContain('Tirar responsável')
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Pegar')
    expect(wrapper.findAll('button').map((b) => b.text())).not.toContain('Largar')
  })

  it('lets a Funcionário "Pegar" a job with no responsável', async () => {
    signedInAs('staff', worker)
    const kit = use()
    const { wrapper } = await openProducao()

    expect(buttonsOf(card(wrapper, 'Mesa de jantar'))).toEqual(['Iniciar', 'Pegar'])
    expect(buttonsOf(card(wrapper, 'Mesa de jantar'))).not.toContain('Escolher responsável')
    expect(action(wrapper, 'Pegar', 'Mesa de jantar').classes()).toContain('enc-button--quiet')
    await press(wrapper, 'Pegar', 'Mesa de jantar')

    expect(kit.seen.moves).toEqual([{ route: 'take', id: mesa.orderItemId, body: { version: 0 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Você pegou Mesa de jantar.')
    expect(plain(card(wrapper, 'Mesa de jantar').text())).toContain('Responsável: Ana Souza')
  })

  it('lets a Funcionário "Largar" their own job only', async () => {
    signedInAs('staff', worker)
    const bruno = { id: '0190f3c4-5e1a-7b2c-8d3e-000000006002', name: 'Bruno Lima' }
    const kit = use({ jobs: [{ ...cadeira }, { ...estante, assignee: bruno }] })
    const { wrapper } = await openProducao('/producao', 'Cadeira')

    expect(buttonsOf(card(wrapper, 'Cadeira'))).toContain('Largar')
    expect(action(wrapper, 'Largar', 'Cadeira').classes()).toContain('enc-button--quiet')
    expect(buttonsOf(card(wrapper, 'Estante'))).not.toContain('Largar')
    expect(buttonsOf(card(wrapper, 'Estante'))).not.toContain('Pegar')
    await press(wrapper, 'Largar', 'Cadeira')

    expect(kit.seen.moves).toEqual([{ route: 'drop', id: cadeira.orderItemId, body: { version: 3 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Você largou Cadeira.')
    expect(buttonsOf(card(wrapper, 'Cadeira'))).toContain('Pegar')
  })

  it('says "Este trabalho já tem responsável." when someone took it first, and shows who', async () => {
    signedInAs('staff', worker)
    use({}, http.post('*/api/v1/admin/production/jobs/:id/take', () => problem(409, 'already_assigned', 'x')))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Pegar', 'Mesa de jantar')

    expect(wrapper.get('[role=alert]').text()).toBe('Este trabalho já tem responsável.')
    // Not a stale board: nothing to reload by hand, the board was read again.
    expect(wrapper.findAll('button').some((b) => b.text() === 'Recarregar')).toBe(false)
  })

  it('says only the responsável can drop a job (not_assignee)', async () => {
    signedInAs('staff', worker)
    use({}, http.post('*/api/v1/admin/production/jobs/:id/drop', () => problem(409, 'not_assignee', 'x')))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Largar', 'Cadeira')

    expect(wrapper.get('[role=alert]').text()).toBe('Só o responsável pode largar este trabalho.')
  })

  it('says someone else took the job when the Dono chooses with a stale version', async () => {
    const kit = use()
    const { wrapper } = await openProducao()
    const target = kit.jobs[0]
    if (target === undefined) throw new Error('no job')
    target.version = 1

    await press(wrapper, 'Escolher responsável', 'Mesa de jantar')
    await wrapper.get('[role=dialog]').findAll('ul button')[0]?.trigger('click')
    await flushPromises()

    // The sheet stays open with the refusal and "Recarregar".
    const sheet = wrapper.get('[role=dialog]')
    expect(sheet.get('[role=alert]').text()).toContain('Outra pessoa mexeu neste trabalho.')
    await sheet.findAll('button').find((b) => b.text() === 'Recarregar')?.trigger('click')
    await flushPromises()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('offers "Tentar de novo" when the team cannot be read', async () => {
    use({}, http.get('*/api/v1/admin/members', () => new HttpResponse(null, { status: 500 }), { once: true }))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Escolher responsável', 'Mesa de jantar')
    expect(wrapper.get('[role=dialog] [role=alert]').text()).toContain('O servidor não respondeu.')

    await wrapper.get('[role=dialog]').findAll('button').find((b) => b.text() === 'Tentar de novo')?.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=dialog]').findAll('ul button')).toHaveLength(3)
  })

  it('reads every page of the team', async () => {
    const pages: (string | null)[] = []
    use({}, http.get('*/api/v1/admin/members', ({ request }) => {
      const cursor = new URL(request.url).searchParams.get('cursor')
      pages.push(cursor)
      if (cursor === null) return HttpResponse.json({ items: [{ userId: meId, name: 'Ana Souza', email: 'a@x.com', role: 'owner', joinedAt: '2026-01-01T10:00:00Z' }], nextCursor: 'p2' })
      return HttpResponse.json({ items: [{ userId: '0190f3c4-5e1a-7b2c-8d3e-000000006009', name: 'Eva Melo', email: 'e@x.com', role: 'staff', joinedAt: '2026-01-02T10:00:00Z' }] })
    }))
    const { wrapper } = await openProducao()

    await press(wrapper, 'Escolher responsável', 'Mesa de jantar')

    await waitFor(() => expect(wrapper.get('[role=dialog]').findAll('ul button').map((b) => plain(b.text()))).toEqual(['Ana SouzaDono', 'Eva MeloFuncionário']))
    expect(pages).toEqual([null, 'p2'])
  })
})

describe('Capacidade desta semana', () => {
  it('shows this week\'s units against the capacity above the board, in the same view', async () => {
    const kit = use()
    const { wrapper } = await openProducao()
    await waitFor(() => expect(wrapper.find('section.capacity').exists()).toBe(true))

    const panel = wrapper.get('section.capacity')
    expect(panel.get('h2').text()).toBe('Capacidade desta semana')
    expect(panel.text()).toContain('12 de 40 unidades')
    expect(panel.text()).toContain('Semana de 30/11/2026 a 06/12/2026')
    expect(panel.get('.meter span').attributes('style')).toContain('width: 30%')
    // It stands above the board it limits.
    expect(panel.element.compareDocumentPosition(wrapper.get('[role=tablist][aria-label="Colunas do quadro"]').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(kit.seen.weeks).toBe(1)
  })

  it('leads to "Semanas" with "Ver as próximas semanas"', async () => {
    use()
    const { wrapper, router } = await openProducao()
    await waitFor(() => expect(wrapper.find('section.capacity').exists()).toBe(true))

    await wrapper.get('section.capacity').findAll('button').find((b) => b.text() === 'Ver as próximas semanas')?.trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Esta semana'))

    expect(router.currentRoute.value.query.tab).toBe('semanas')
    expect(wrapper.find('section.capacity').exists()).toBe(false)
  })

  it('without a capacity says there is no limit and draws no bar', async () => {
    use({ capacity: null })
    const { wrapper } = await openProducao()
    await waitFor(() => expect(wrapper.find('section.capacity').exists()).toBe(true))

    const panel = wrapper.get('section.capacity')
    expect(panel.text()).toContain('12 unidades')
    expect(panel.text()).toContain('Sem limite por semana.')
    expect(panel.find('.meter').exists()).toBe(false)
  })

  it('caps the bar at its full width when the week is over the capacity, and still says the units', async () => {
    use({ capacity: 10 })
    const { wrapper } = await openProducao()
    await waitFor(() => expect(wrapper.find('section.capacity').exists()).toBe(true))

    const panel = wrapper.get('section.capacity')
    expect(panel.text()).toContain('12 de 10 unidades')
    expect(panel.get('.meter span').attributes('style')).toContain('width: 100%')
  })

  it('links "Configurações" for whoever sets the capacity, and names it as text for the rest', async () => {
    signedInAs('owner', [...manager, 'settings:write'])
    use({ capacity: null })
    const owner = await openProducao()
    await waitFor(() => expect(owner.wrapper.find('section.capacity').exists()).toBe(true))
    expect(owner.wrapper.get('section.capacity').find('a').text()).toBe('Configurações')
    closeApps()

    signedInAs('admin', manager)
    use({ capacity: null })
    const admin = await openProducao()
    await waitFor(() => expect(admin.wrapper.find('section.capacity').exists()).toBe(true))
    expect(admin.wrapper.get('section.capacity').find('a').exists()).toBe(false)
    expect(admin.wrapper.get('section.capacity').text()).toContain('Configurações')
  })

  it('keeps the board when the capacity cannot be read', async () => {
    use({}, http.get('*/api/v1/admin/production/weeks', () => new HttpResponse(null, { status: 500 })))
    const { wrapper } = await openProducao()

    await flushPromises()
    expect(wrapper.find('section.capacity').exists()).toBe(false)
    expect(wrapper.findAll('article')).toHaveLength(4)
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
  })
})

describe('Semanas', () => {
  it('lists the next six weeks, this one first and marked, with units and jobs', async () => {
    const kit = use()
    const { wrapper } = await openProducao('/producao?tab=semanas', 'Semana de')

    const weeks = wrapper.findAll('section.week')
    expect(kit.seen.weeks).toBe(1)
    expect(weeks).toHaveLength(6)
    expect(weeks.map((week) => week.get('h2').text())).toEqual([
      'Semana de 30/11/2026 a 06/12/2026',
      'Semana de 07/12/2026 a 13/12/2026',
      'Semana de 14/12/2026 a 20/12/2026',
      'Semana de 21/12/2026 a 27/12/2026',
      'Semana de 28/12/2026 a 03/01/2027',
      'Semana de 04/01/2027 a 10/01/2027',
    ])
    expect(weeks.filter((week) => week.text().includes('Esta semana')).map((week) => week.get('h2').text())).toEqual(['Semana de 30/11/2026 a 06/12/2026'])
    expect(weeks.map((week) => week.get('p').text())).toEqual(['12 de 40 unidades', '4 de 40 unidades', '0 de 40 unidades', '0 de 40 unidades', '0 de 40 unidades', '0 de 40 unidades'])
    expect(weeks[0]?.findAll('li').map((li) => li.text())).toEqual(['8× Mesa de jantar · P-0231', '4× Cadeira · P-0232'])
    expect(weeks[2]?.text()).toContain('Nenhum trabalho nesta semana.')
    expect(wrapper.text()).not.toContain('Sem limite por semana')
  })

  it('without a capacity says there is no limit, with a link to Configurações for the Dono', async () => {
    signedInAs('owner', owner)
    use({ capacity: null })
    const { wrapper } = await openProducao('/producao?tab=semanas', 'Semana de')

    expect(plain(wrapper.get('p.muted').text())).toBe('Sem limite por semana. Defina a capacidade em Configurações.')
    expect(link(wrapper.get('p.muted'), 'Configurações').attributes('href')).toBe('/configuracoes')
    expect(wrapper.findAll('section.week').map((week) => week.get('p').text())).toEqual(['12 unidades', '4 unidades', '0 unidades', '0 unidades', '0 unidades', '0 unidades'])
  })

  it('shows the same sentence without a link to an Admin, who cannot open Configurações', async () => {
    use({ capacity: null })
    const { wrapper } = await openProducao('/producao?tab=semanas', 'Semana de')

    expect(plain(wrapper.get('p.muted').text())).toBe('Sem limite por semana. Defina a capacidade em Configurações.')
    expect(wrapper.get('p.muted').find('a').exists()).toBe(false)
  })

  it('switches between the tabs and reads each one again', async () => {
    const kit = use()
    const { wrapper } = await openProducao()

    await wrapper.get('#tab-semanas').trigger('click')
    await waitFor(() => expect(wrapper.findAll('section.week')).toHaveLength(6))
    expect(wrapper.get('#tab-semanas').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('fieldset.filter').exists()).toBe(false)

    await wrapper.get('#tab-quadro').trigger('click')
    await waitFor(() => expect(kit.seen.boards).toHaveLength(2))
  })

  it('offers "Tentar de novo" when the weeks cannot be read', async () => {
    use({}, http.get('*/api/v1/admin/production/weeks', () => new HttpResponse(null, { status: 500 })))
    const { wrapper } = await openApp('/producao?tab=semanas')

    await waitFor(() => expect(wrapper.get('[role=alert]').text()).toContain('O servidor não respondeu.'))
    expect(buttonsOf(wrapper)).toContain('Tentar de novo')
  })

  it('goes to the Produção-off screen when the weeks answer production_disabled', async () => {
    use({}, http.get('*/api/v1/admin/production/weeks', () => problem(409, 'production_disabled', 'x')))
    const { wrapper } = await openApp('/producao?tab=semanas')

    await waitFor(() => expect(wrapper.text()).toContain('A Produção própria está desligada nesta loja.'))
  })
})

describe('dates', () => {
  it('shows the dates the API sent, written as dd/mm/aaaa', async () => {
    use({ jobs: [{ ...banco, arrivalLimit: '2027-02-01', expectedDate: '2027-01-31' }] })
    const { wrapper } = await openProducao('/producao', 'Banco')

    const text = plain(card(wrapper, 'Banco').text())
    expect(text).toContain('Precisa chegar até 01/02/2027')
    expect(text).toContain('Previsto: 31/01/2027')
  })
})
