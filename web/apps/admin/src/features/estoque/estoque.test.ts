import type { Permission } from '@encomendo/api'
import { enableAutoUnmount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest'

import { button, closeApps, field, link, openApp } from '../../testing/app'
import { problem } from '../catalogo/testkit'
import { authSession, gate } from '../../testing/fixtures'
import { todayHandler } from '../../testing/today'
import { type Backend, camisetaG, camisetaId, camisetaM, canecaId, caneca, movements, serve, sizeChoices } from './testkit'
import { waitFor } from '../../testing/waits'

const server = setupServer()
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())
enableAutoUnmount(afterEach)
afterEach(closeApps)

const adjuster: Permission[] = ['order:read', 'catalog:read', 'inventory:adjust', 'purchase:write', 'settings:read']
const reader: Permission[] = ['order:read', 'settings:read']

const signedInAs = (role: 'owner' | 'admin' | 'staff' | 'viewer', permissions: Permission[]) =>
  server.use(http.post('*/auth/refresh', () => HttpResponse.json(authSession({ role, permissions }))))

/** use answers the reads and writes of Estoque; `extra` handlers go first, so a test can change one answer. */
function use(backend: Backend = {}, ...extra: Parameters<typeof server.use>) {
  const kit = serve(backend)
  server.use(todayHandler(), ...extra, ...kit.handlers)
  return kit
}

async function openEstoque(path = '/estoque', ready = 'Camiseta') {
  const app = await openApp(path)
  await waitFor(() => expect(app.wrapper.text()).toContain(ready))
  return app
}

/** row finds a table row by what it says, such as "Tamanho: G". */
function row(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('tbody tr').find((tr) => tr.text().includes(text))
  if (found === undefined) throw new Error(`no row with ${text}`)
  return found
}

/**
 * rowAction presses a row's action by its visible text. "Ajustar", "Estoque mínimo" and "Repor estoque" sit
 * behind the row's "Mais ações" for the roles that change the stock, so it opens that menu first; "Movimentos" stays in view.
 */
async function rowAction(wrapper: VueWrapper, text: string, action: string) {
  const tr = row(wrapper, text)
  if (!tr.findAll('button').some((b) => b.text() === action)) await button(tr, 'Mais ações').trigger('click')
  await button(tr, action).trigger('click')
}

const dialog = (wrapper: VueWrapper) => wrapper.get('[role=dialog]')
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

beforeEach(() => {
  signedInAs('admin', adjuster)
})

describe('the Estoque menu entry and route', () => {
  it('sits after Compras and before Catálogo when the store uses Estoque', async () => {
    use()
    const { wrapper } = await openApp('/estoque')

    await waitFor(() => expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).toContain('Estoque'))
    const entries = wrapper.findAll('nav a.menu-link').map((a) => a.text())
    expect(entries.slice(0, 5)).toEqual(['Hoje', 'Pedidos', 'Compras', 'Estoque', 'Catálogo'])
    expect(link(wrapper, 'Estoque').attributes('href')).toBe('/estoque')
  })

  it('is hidden while the store has Estoque off', async () => {
    use({ stockEnabled: false })
    const { wrapper } = await openApp('/hoje')
    server.use(todayHandler())
    await flushPromises()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Estoque')
  })

  it('shows for a Funcionário, who only reads, with no way to change the stock', async () => {
    signedInAs('staff', reader)
    use()
    const { wrapper } = await openEstoque()

    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).toContain('Estoque')
    const names = wrapper.findAll('button').map((b) => b.text())
    expect(names).not.toContain('Entrada')
    expect(names).not.toContain('Ajustar')
    expect(names).not.toContain('Estoque mínimo')
    expect(names).not.toContain('Repor estoque')
    const g = row(wrapper, 'Tamanho: G')
    expect(g.findAll('button').map((b) => b.text())).toEqual(['Movimentos'])
    expect(button(g, 'Movimentos').classes()).toContain('enc-button--quiet')
    expect(wrapper.findAll('.enc-action-menu')).toHaveLength(0)
    // No Contagem either: counting writes.
    expect(wrapper.find('[role=tablist]').exists()).toBe(false)
  })

  it('shows for a Visualizador too, and ?tab=contagem leads back to Itens', async () => {
    signedInAs('viewer', reader)
    use()
    const { wrapper } = await openEstoque('/estoque?tab=contagem')

    expect(wrapper.find('section.enc-workshop').exists()).toBe(false)
    expect(wrapper.text()).toContain('Em estoque')
  })

  it('says Estoque is off when the API refuses with stock_disabled, and leads to Hoje', async () => {
    use({}, http.get('*/api/v1/admin/inventory/stock', () => problem(409, 'stock_disabled', 'Estoque desligado')))
    const { wrapper, router } = await openEstoque('/estoque', 'O Estoque está desligado nesta loja.')

    // The menu stops offering it.
    expect(wrapper.findAll('nav a.menu-link').map((a) => a.text())).not.toContain('Estoque')
    expect(wrapper.text()).not.toContain('Camiseta')
    await link(wrapper.get('section.estoque'), 'Ir para Hoje').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('hoje')
  })
})

describe('Itens', () => {
  it('lists every item de estoque with its quantities, and a variation shows its choices under the name', async () => {
    use()
    const { wrapper } = await openEstoque()

    expect(wrapper.get('h1').text()).toBe('Estoque')
    expect(wrapper.findAll('thead th').map((th) => th.text())).toEqual(['Item', 'Em estoque', 'Reservado', 'Disponível', 'Mínimo', 'Ações'])
    const m = row(wrapper, 'Tamanho: M')
    expect(m.get('th').text()).toContain('Camiseta')
    expect(m.get('th .choices').text()).toBe('Tamanho: M')
    expect(m.findAll('td').map((td) => td.text())).toEqual(['10', '2', '8', '5', expect.any(String)])
    // An item with no minimum shows a dash, and one without choices shows none.
    expect(row(wrapper, 'Caneca branca').find('.choices').exists()).toBe(false)
    expect(row(wrapper, 'Caneca branca').findAll('td')[3]?.text()).toBe('—')
  })

  it('stands the list on a sheet and keeps the three quantities side by side, each named, with the numbers on the right', async () => {
    use()
    const { wrapper } = await openEstoque()

    expect(wrapper.get('.list-sheet').find('table').exists()).toBe(true)
    const heads = wrapper.findAll('thead th').map((th) => th.text())
    expect(heads.slice(1, 4)).toEqual(['Em estoque', 'Reservado', 'Disponível'])
    for (const label of ['Em estoque', 'Reservado', 'Disponível', 'Mínimo']) {
      expect(wrapper.get(`thead th.num:nth-of-type(${heads.indexOf(label) + 1})`).text()).toBe(label)
      expect(row(wrapper, 'Tamanho: M').get(`td[data-label="${label}"]`).classes()).toContain('num')
    }
  })

  it('makes each item a compact row on the phone: the name on its own line, the counts as meta cells, the actions last', async () => {
    use()
    const { wrapper } = await openEstoque()

    expect(wrapper.get('table').classes()).toContain('enc-cards--rows')
    expect(wrapper.get('table').classes()).not.toContain('enc-cards--aside')
    const m = row(wrapper, 'Tamanho: M')
    expect(m.get('th').classes()).toContain('enc-cards__title')
    for (const label of ['Em estoque', 'Reservado', 'Disponível', 'Mínimo']) expect(m.get(`td[data-label="${label}"]`).classes()).toContain('enc-cards__meta')
    expect(m.findAll('td').at(-1)?.classes()).toContain('enc-cards__actions')
  })

  it('marks only the items below their minimum with "Estoque baixo", by icon and word', async () => {
    use()
    const { wrapper } = await openEstoque()

    const badge = row(wrapper, 'Tamanho: G').get('.low-badge')
    expect(badge.text()).toBe('Estoque baixo')
    expect(badge.find('svg').exists()).toBe(true)
    expect(row(wrapper, 'Tamanho: M').find('.low-badge').exists()).toBe(false)
    expect(row(wrapper, 'Caneca branca').find('.low-badge').exists()).toBe(false)
  })

  it('waits with "Carregando o estoque…" and then says there is nothing yet', async () => {
    const reading = gate()
    use({ stock: [] }, http.get('*/api/v1/admin/inventory/stock', async () => {
      await reading.opened
      return HttpResponse.json({ items: [], review: [] })
    }))
    const { wrapper } = await openApp('/estoque')
    expect(wrapper.text()).toContain('Carregando o estoque…')

    reading.open()
    await waitFor(() => expect(wrapper.text()).toContain('Nenhum item em estoque ainda. Use Entrada para registrar o que você tem.'))
  })

  it('reads only the low items with "Estoque baixo", and says "Nenhum item encontrado." for a filter with none', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()

    await field(wrapper, 'Estoque baixo').setValue(true)
    await waitFor(() => expect(kit.seen.lists.at(-1)?.get('low')).toBe('true'))
    await waitFor(() => expect(wrapper.findAll('tbody tr')).toHaveLength(1))
    expect(wrapper.get('tbody').text()).toContain('Tamanho: G')

    kit.stock.forEach((item) => (item.low = false))
    await field(wrapper, 'Todos').setValue(true)
    await waitFor(() => expect(wrapper.findAll('tbody tr')).toHaveLength(3))
    await field(wrapper, 'Estoque baixo').setValue(true)
    await waitFor(() => expect(wrapper.text()).toContain('Nenhum item encontrado.'))
  })

  it('searches by name after a pause, and Enter searches at once', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()

    await field(wrapper, 'Buscar item').setValue('caneca')
    await waitFor(() => expect(kit.seen.lists.at(-1)?.get('q')).toBe('caneca'))
    await waitFor(() => expect(wrapper.findAll('tbody tr')).toHaveLength(1))

    await field(wrapper, 'Buscar item').setValue('zzz')
    await wrapper.get('form[role=search]').trigger('submit')
    await waitFor(() => expect(wrapper.text()).toContain('Nenhum item encontrado.'))
  })

  it('lists the items to review above the table, with "Ajustar" to set their count to zero', async () => {
    const stale = { ...camisetaG, id: '0190f3c4-5e1a-7b2c-8d3e-000000009001', name: 'Boné', choices: [], low: false, onHand: 4 }
    use({ review: [{ stockItem: stale, reason: 'options_changed' }] })
    const { wrapper } = await openEstoque()

    const section = wrapper.get('section.review')
    expect(section.get('h2').text()).toBe('Revise o estoque')
    expect(section.text()).toContain('Boné: as opções que separam o estoque mudaram. Ajuste esta contagem para zero e registre de novo nas variações certas.')
    // Above the table, and not a row of it.
    expect(wrapper.get('.review').element.compareDocumentPosition(wrapper.get('table').element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    await button(section, 'Ajustar').trigger('click')
    expect(dialog(wrapper).get('h2').text()).toBe('Ajustar')
    expect(field(dialog(wrapper), 'Nova quantidade em estoque').element).toHaveProperty('value', '4')
  })

  it('says why a read failed, with "Tentar de novo"', async () => {
    use({}, http.get('*/api/v1/admin/inventory/stock', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openEstoque('/estoque', 'O servidor não respondeu')

    server.use(...serve().handlers)
    await button(wrapper, 'Tentar de novo').trigger('click')
    await waitFor(() => expect(wrapper.text()).toContain('Caneca branca'))
  })

  it('says there is nothing in stock yet on Contagem too, as Itens does', async () => {
    use({ stock: [] })
    const { wrapper } = await openEstoque('/estoque?tab=contagem', 'Nenhum item em estoque ainda.')

    expect(wrapper.get('section.count').text()).toContain('Nenhum item em estoque ainda. Use Entrada para registrar o que você tem.')
  })

  it('shows "Entrada", "Movimentos" and "Mais ações" on every row, with names a screen reader can tell apart', async () => {
    use()
    const { wrapper } = await openEstoque()

    const g = row(wrapper, 'Tamanho: G')
    expect(g.findAll('button').map((b) => b.text())).toEqual(['Entrada', 'Movimentos', 'Mais ações'])
    expect(g.findAll('button').map((b) => b.attributes('aria-label'))).toEqual([
      'Entrada de Camiseta Tamanho: G',
      'Movimentos de Camiseta Tamanho: G',
      'Mais ações de Camiseta Tamanho: G',
    ])
    // A quiet button with a plus, so it does not read as a second copy of the toolbar's "Entrada".
    expect(button(g, 'Entrada').classes()).toContain('enc-button--quiet')
    expect(button(g, 'Entrada').find('svg[aria-hidden="true"]').exists()).toBe(true)
  })

  it('holds Ajustar, Estoque mínimo and Repor estoque, as quiet buttons, in the row menu', async () => {
    use()
    const { wrapper } = await openEstoque()

    const g = row(wrapper, 'Tamanho: G')
    await button(g, 'Mais ações').trigger('click')
    const panel = g.get('.enc-action-menu__panel')
    expect(panel.findAll('button').map((b) => b.text())).toEqual(['Ajustar', 'Estoque mínimo', 'Repor estoque'])
    expect(panel.findAll('button').map((b) => b.attributes('aria-label'))).toEqual([
      'Ajustar Camiseta Tamanho: G',
      'Estoque mínimo de Camiseta Tamanho: G',
      'Repor estoque de Camiseta Tamanho: G',
    ])
    expect(panel.findAll('button').every((b) => b.classes().includes('enc-button--quiet'))).toBe(true)
  })

  it('closes the row menu once an action is chosen, and opens that action\'s sheet', async () => {
    use()
    const { wrapper } = await openEstoque()

    const g = row(wrapper, 'Tamanho: G')
    await button(g, 'Mais ações').trigger('click')
    await button(g, 'Estoque mínimo').trigger('click')

    expect(g.find('.enc-action-menu__panel').exists()).toBe(false)
    expect(dialog(wrapper).get('h2').text()).toBe('Estoque mínimo')
  })
})

describe('Entrada', () => {
  async function openEntry(wrapper: VueWrapper) {
    await button(wrapper.get('.enc-toolbar'), 'Entrada').trigger('click')
    await waitFor(() => expect(dialog(wrapper).text()).toContain('Caneca branca'))
    return dialog(wrapper)
  }

  it('searches the catalog for Estoque items only, and asks for each option that splits the stock', async () => {
    use()
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)

    expect(sheet.get('h2').text()).toBe('Entrada')
    // The item bought to order is not offered.
    expect(sheet.text()).not.toContain('Banco de couro')
    await button(sheet, 'Camiseta').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Tamanho'))

    // Gravação does not split the stock, so it is not asked.
    expect(sheet.findAll('label').map((l) => l.text())).toEqual(expect.arrayContaining(['Tamanho', 'Quantidade', 'Observação']))
    expect(sheet.text()).not.toContain('Gravação')
    expect(sheet.text()).toContain('Opcional.')
    expect(sheet.findAll('select option').map((o) => o.text())).toEqual(['Escolha…', 'P', 'M', 'G'])
  })

  it('asks for the item, each choice and a quantity above zero before anything is sent', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)

    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('Escolha o item.')

    await button(sheet, 'Camiseta').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Tamanho'))
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('Escolha Tamanho.')
    expect(sheet.text()).toContain('Informe uma quantidade maior que zero.')

    await field(sheet, 'Quantidade').setValue('0')
    await field(sheet, 'Tamanho').setValue(sizeChoices.M)
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('Informe uma quantidade maior que zero.')
    expect(sheet.text()).not.toContain('Escolha Tamanho.')
    expect(kit.seen.entries).toHaveLength(0)
  })

  it('records the entry, says what it did and shows the new quantity', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)
    await button(sheet, 'Camiseta').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Tamanho'))

    await field(sheet, 'Tamanho').setValue(sizeChoices.M)
    await field(sheet, 'Quantidade').setValue('4')
    await field(sheet, 'Observação').setValue('Caixa nova')
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()

    expect(kit.seen.entries).toHaveLength(1)
    expect(kit.seen.entries[0]?.body).toEqual({ catalogItemId: camisetaId, choiceIds: [sizeChoices.M], quantity: 4, note: 'Caixa nova' })
    expect(kit.seen.entries[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('Entrada registrada: 4× Camiseta · Tamanho: M.')
    await waitFor(() => expect(row(wrapper, 'Tamanho: M').findAll('td')[0]?.text()).toBe('14'))
  })

  it('opens on the row\'s item with its choice picked, and sends no note when none was typed', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()

    await button(row(wrapper, 'Tamanho: G'), 'Entrada').trigger('click')
    await waitFor(() => expect(dialog(wrapper).text()).toContain('Tamanho'))
    const sheet = dialog(wrapper)
    expect(sheet.text()).toContain('Camiseta')
    expect(field(sheet, 'Tamanho').element).toHaveProperty('value', sizeChoices.G)
    // The row chose the item: there is nothing to change it to.
    expect(sheet.findAll('button').map((b) => b.text())).not.toContain('Trocar item')

    await field(sheet, 'Quantidade').setValue('2')
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()

    expect(kit.seen.entries[0]?.body).toEqual({ catalogItemId: camisetaId, choiceIds: [sizeChoices.G], quantity: 2 })
  })

  it('sends an item without split options with an empty list of choices', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)

    await button(sheet, 'Caneca branca').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Trocar item'))
    await field(sheet, 'Quantidade').setValue('5')
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()

    expect(kit.seen.entries[0]?.body).toEqual({ catalogItemId: canecaId, choiceIds: [], quantity: 5 })
  })

  it('keeps the Idempotency-Key when a lost answer is retried, and makes a new one for the next entry', async () => {
    const keys: (string | null)[] = []
    let attempts = 0
    const kit = use(
      {},
      http.post('*/api/v1/admin/inventory/entries', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        attempts += 1
        return attempts === 1 ? HttpResponse.error() : HttpResponse.json(camisetaM, { status: 201 })
      }),
    )
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)
    await button(sheet, 'Caneca branca').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Trocar item'))
    await field(sheet, 'Quantidade').setValue('5')

    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()
    expect(sheet.get('[role=alert]').text()).toContain('Sem conexão')
    await button(sheet, 'Registrar entrada').trigger('submit')
    await flushPromises()

    expect(keys).toHaveLength(2)
    expect(keys[0]).toBe(keys[1])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)

    // A new entry, even of the same quantity, is a new action.
    const again = await openEntry(wrapper)
    await button(again, 'Caneca branca').trigger('click')
    await waitFor(() => expect(again.text()).toContain('Trocar item'))
    await field(again, 'Quantidade').setValue('5')
    await button(again, 'Registrar entrada').trigger('submit')
    await flushPromises()
    expect(keys[2]).not.toBe(keys[0])
    expect(kit.seen.entries).toHaveLength(0)
  })

  it('searches the catalog as the person types, and "Trocar item" goes back to the search', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openEntry(wrapper)

    await field(sheet, 'Item').setValue('caneca')
    await waitFor(() => expect(kit.seen.catalogQueries.at(-1)).toBe('caneca'))
    await waitFor(() => expect(sheet.findAll('ul.results li')).toHaveLength(1))
    await button(sheet, 'Caneca branca').trigger('click')
    await waitFor(() => expect(sheet.text()).toContain('Trocar item'))

    await button(sheet, 'Trocar item').trigger('click')
    await waitFor(() => expect(sheet.findAll('ul.results li')).toHaveLength(2))
    expect(kit.seen.catalogQueries.at(-1)).toBeNull()
  })

  it('says why the catalog could not be read', async () => {
    use({}, http.get('*/api/v1/admin/catalog/items', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openEstoque()
    await button(wrapper.get('.enc-toolbar'), 'Entrada').trigger('click')

    await waitFor(() => expect(dialog(wrapper).text()).toContain('O servidor não respondeu.'))
  })

  it('says so when no Estoque item matches', async () => {
    use({ catalog: [] })
    const { wrapper } = await openEstoque()
    await button(wrapper.get('.enc-toolbar'), 'Entrada').trigger('click')

    await waitFor(() => expect(dialog(wrapper).text()).toContain('Nenhum item de Estoque encontrado.'))
  })
})

describe('Ajustar', () => {
  async function openAdjust(wrapper: VueWrapper, text = 'Tamanho: M') {
    await rowAction(wrapper, text, 'Ajustar')
    return dialog(wrapper)
  }

  it('starts at what is on the shelf and shows what is reserved', async () => {
    use()
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)

    expect(sheet.get('h2').text()).toBe('Ajustar')
    expect(field(sheet, 'Nova quantidade em estoque').element).toHaveProperty('value', '10')
    expect(sheet.text()).toContain('Reservado: 2')
    expect(sheet.findAll('select option').map((o) => o.text())).toEqual(['Escolha…', 'Contagem', 'Perda', 'Avaria', 'Correção'])
    expect(sheet.text()).toContain('Opcional.')
  })

  it('refuses the same quantity, one below the reserved and a missing reason, without calling the API', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)

    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('A quantidade é a mesma de agora.')
    expect(sheet.text()).toContain('Escolha o motivo.')

    await field(sheet, 'Nova quantidade em estoque').setValue('1')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('A quantidade não pode ficar abaixo do reservado (2).')

    await field(sheet, 'Nova quantidade em estoque').setValue('abc')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('Use um número inteiro de 0 a 1000000.')
    expect(kit.seen.adjustments).toHaveLength(0)
  })

  it('sets the quantity with the reason, the note and the version read, then says what it did', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)

    await field(sheet, 'Nova quantidade em estoque').setValue('7')
    await field(sheet, 'Motivo').setValue('loss')
    await field(sheet, 'Observação').setValue('Caixa molhada')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()

    expect(kit.seen.adjustments).toEqual([{ id: camisetaM.id, body: { onHand: 7, reason: 'loss', note: 'Caixa molhada', version: 3 } }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get('[role=status]').text()).toBe('Estoque ajustado: Camiseta · Tamanho: M agora tem 7.')
    await waitFor(() => expect(row(wrapper, 'Tamanho: M').findAll('td')[0]?.text()).toBe('7'))
  })

  it('shows the API\'s own message for a quantity it refused', async () => {
    use(
      {},
      http.post('*/api/v1/admin/inventory/stock/:id/adjustments', () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'onHand', message: 'A quantidade não pode ficar abaixo do reservado (2).' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)
    await field(sheet, 'Nova quantidade em estoque').setValue('5')
    await field(sheet, 'Motivo').setValue('count')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()

    expect(sheet.text()).toContain('A quantidade não pode ficar abaixo do reservado (2).')
    expect(wrapper.find('[role=dialog]').exists()).toBe(true)
  })

  it('says someone changed the item first and reads the list again on "Recarregar"', async () => {
    const kit = use({}, http.post('*/api/v1/admin/inventory/stock/:id/adjustments', () => problem(409, 'version_conflict', 'Conflito')))
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)
    await field(sheet, 'Nova quantidade em estoque').setValue('5')
    await field(sheet, 'Motivo').setValue('count')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()

    expect(sheet.get('[role=alert]').text()).toBe('Outra pessoa alterou este item de estoque. Recarregue para ver a versão atual.')
    const reads = kit.seen.lists.length
    await button(sheet, 'Recarregar').trigger('click')
    await flushPromises()

    expect(kit.seen.lists.length).toBe(reads + 1)
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('turns to the "desligado" state when Estoque was turned off meanwhile', async () => {
    use({}, http.post('*/api/v1/admin/inventory/stock/:id/adjustments', () => problem(409, 'stock_disabled', 'Estoque desligado')))
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)
    await field(sheet, 'Nova quantidade em estoque').setValue('5')
    await field(sheet, 'Motivo').setValue('count')
    await button(sheet, 'Salvar ajuste').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain('O Estoque está desligado nesta loja.')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('closes with "Cancelar" and writes nothing', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openAdjust(wrapper)

    await button(sheet, 'Cancelar').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(kit.seen.adjustments).toHaveLength(0)
  })
})

describe('Movimentos', () => {
  it('names each movement as the design document does, signs the quantity and says who did it', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Tamanho: M', 'Movimentos')
    await waitFor(() => expect(dialog(wrapper).text()).toContain('Usado no pedido P-0231'))
    const sheet = dialog(wrapper)

    expect(sheet.get('h2').text()).toBe('Movimentos de Camiseta · Tamanho: M')
    expect(sheet.findAll('thead th').map((th) => th.text())).toEqual(['Data', 'Movimento', 'Quantidade', 'Por', 'Referência'])
    const cells = sheet.findAll('tbody tr').map((tr) => tr.findAll('td').map((td) => plain(td.text())))
    expect(cells[0]).toEqual(['27/11/2026', 'Usado no pedido P-0231', '−1', 'Sistema', 'P-0231'])
    expect(cells[1]).toEqual(['26/11/2026', 'Recebido (C-0012)', '+6', 'Ana Souza', 'C-0012'])
    expect(cells[2]).toEqual(['25/11/2026', 'Ajuste: Perda Caixa molhada', '−2', 'Ana Souza', '—'])
    expect(kit.seen.movementPages).toEqual([{ id: camisetaM.id, cursor: null }])
  })

  it('loads the next page with "Carregar mais", and names the remaining kinds', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Tamanho: M', 'Movimentos')
    await waitFor(() => expect(dialog(wrapper).text()).toContain('Carregar mais'))
    const sheet = dialog(wrapper)

    await button(sheet, 'Carregar mais').trigger('click')
    await waitFor(() => expect(sheet.findAll('tbody tr')).toHaveLength(5))

    expect(kit.seen.movementPages.at(-1)).toEqual({ id: camisetaM.id, cursor: 'page-2' })
    const names = sheet.findAll('tbody tr').map((tr) => tr.findAll('td')[1]?.text())
    expect(names[3]).toBe('Com defeito no pedido P-0200')
    expect(names[4]).toBe('Entrada')
    expect(sheet.text()).not.toContain('Carregar mais')
  })

  it('says there are none yet', async () => {
    use({}, http.get('*/api/v1/admin/inventory/stock/:id/movements', () => HttpResponse.json({ items: [] })))
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Caneca branca', 'Movimentos')

    await waitFor(() => expect(dialog(wrapper).text()).toContain('Nenhum movimento ainda.'))
  })

  it('is the one action a Funcionário has, and closes with "Fechar"', async () => {
    signedInAs('staff', reader)
    use()
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Caneca branca', 'Movimentos')
    await waitFor(() => expect(dialog(wrapper).text()).toContain('Usado no pedido P-0231'))

    await button(dialog(wrapper), 'Fechar').trigger('click')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  })

  it('says why the movements could not be read', async () => {
    use({}, http.get('*/api/v1/admin/inventory/stock/:id/movements', () => problem(404, 'not_found', 'Não achei')))
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Caneca branca', 'Movimentos')

    await waitFor(() => expect(dialog(wrapper).get('[role=alert]').text()).toBe('Não achei'))
    expect(button(dialog(wrapper), 'Tentar de novo').exists()).toBe(true)
  })

  it('reads the first page again on "Tentar de novo" after a failed read', async () => {
    let attempts = 0
    use(
      {},
      http.get('*/api/v1/admin/inventory/stock/:id/movements', () => {
        attempts += 1
        return attempts === 1 ? problem(500, 'internal', 'Erro') : HttpResponse.json({ items: movements.slice(0, 1) })
      }),
    )
    const { wrapper } = await openEstoque()
    await rowAction(wrapper, 'Caneca branca', 'Movimentos')
    await waitFor(() => expect(dialog(wrapper).get('[role=alert]').text()).toContain('O servidor não respondeu.'))

    await button(dialog(wrapper), 'Tentar de novo').trigger('click')

    await waitFor(() => expect(dialog(wrapper).text()).toContain('Usado no pedido P-0231'))
    expect(dialog(wrapper).find('[role=alert]').exists()).toBe(false)
  })
})

describe('Estoque mínimo', () => {
  async function openMinimum(wrapper: VueWrapper, text: string) {
    await rowAction(wrapper, text, 'Estoque mínimo')
    return dialog(wrapper)
  }

  it('starts at the minimum, and saves a new one with the version read', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openMinimum(wrapper, 'Tamanho: M')

    expect(sheet.get('h2').text()).toBe('Estoque mínimo')
    expect(field(sheet, 'Avisar quando o disponível ficar abaixo de').element).toHaveProperty('value', '5')
    expect(sheet.text()).toContain('Vazio: sem aviso.')
    await field(sheet, 'Avisar quando o disponível ficar abaixo de').setValue('9')
    await button(sheet, 'Salvar').trigger('submit')
    await flushPromises()

    expect(kit.seen.minimums).toEqual([{ id: camisetaM.id, body: { minQuantity: 9, version: 3 } }])
    expect(wrapper.get('[role=status]').text()).toBe('Mínimo salvo.')
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    // 8 available is now below 9: the badge is the API's `low`.
    await waitFor(() => expect(row(wrapper, 'Tamanho: M').find('.low-badge').exists()).toBe(true))
  })

  it('sends null for an empty field, which removes the warning', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openMinimum(wrapper, 'Tamanho: G')

    await field(sheet, 'Avisar quando o disponível ficar abaixo de').setValue('')
    await button(sheet, 'Salvar').trigger('submit')
    await flushPromises()

    expect(kit.seen.minimums[0]?.body).toEqual({ minQuantity: null, version: 5 })
    await waitFor(() => expect(row(wrapper, 'Tamanho: G').find('.low-badge').exists()).toBe(false))
  })

  it('refuses what is not a whole number without calling the API, and accepts zero', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openMinimum(wrapper, 'Caneca branca')

    await field(sheet, 'Avisar quando o disponível ficar abaixo de').setValue('2,5')
    await button(sheet, 'Salvar').trigger('submit')
    await flushPromises()
    expect(sheet.text()).toContain('Use um número inteiro de 0 a 1000000.')
    expect(kit.seen.minimums).toHaveLength(0)

    await field(sheet, 'Avisar quando o disponível ficar abaixo de').setValue('0')
    await button(sheet, 'Salvar').trigger('submit')
    await flushPromises()
    expect(kit.seen.minimums[0]?.body).toEqual({ minQuantity: 0, version: 2 })
  })

  it('says someone changed the item first, with "Recarregar"', async () => {
    use({}, http.put('*/api/v1/admin/inventory/stock/:id/minimum', () => problem(409, 'version_conflict', 'Conflito')))
    const { wrapper } = await openEstoque()
    const sheet = await openMinimum(wrapper, 'Caneca branca')
    await field(sheet, 'Avisar quando o disponível ficar abaixo de').setValue('3')
    await button(sheet, 'Salvar').trigger('submit')
    await flushPromises()

    expect(sheet.get('[role=alert]').text()).toBe('Outra pessoa alterou este item de estoque. Recarregue para ver a versão atual.')
    expect(button(sheet, 'Recarregar').exists()).toBe(true)
  })
})

describe('Repor estoque', () => {
  async function openRestock(wrapper: VueWrapper, text: string) {
    await rowAction(wrapper, text, 'Repor estoque')
    await flushPromises()
    return dialog(wrapper)
  }

  it('suggests the minimum less what is available, at least 1, and says which supplier gets it', async () => {
    use()
    const { wrapper } = await openEstoque()

    // G: minimum 4, available 2: two to buy.
    const sheet = await openRestock(wrapper, 'Tamanho: G')
    expect(sheet.get('h2').text()).toBe('Repor estoque')
    expect(field(sheet, 'Quantidade').element).toHaveProperty('value', '2')
    await waitFor(() => expect(sheet.text()).toContain('Entra em Compras para Couros Paulista.'))
    await button(sheet, 'Cancelar').trigger('click')

    // M has more than its minimum available: still at least 1.
    const other = await openRestock(wrapper, 'Tamanho: M')
    expect(field(other, 'Quantidade').element).toHaveProperty('value', '1')
  })

  it('adds the line to Compras, then offers "Ver em Compras"', async () => {
    const kit = use()
    const { wrapper, router } = await openEstoque()
    const sheet = await openRestock(wrapper, 'Tamanho: G')

    await field(sheet, 'Quantidade').setValue('6')
    await button(sheet, 'Adicionar a Compras').trigger('submit')
    await flushPromises()

    expect(kit.seen.restocks).toEqual([{ body: { stockItemId: camisetaG.id, quantity: 6 }, key: expect.stringMatching(/^[0-9a-f-]{36}$/) }])
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    const notice = wrapper.get('[role=status]')
    expect(notice.text()).toContain('6× Camiseta · Tamanho: G adicionado a Compras.')
    server.use(http.get('*/api/v1/admin/purchasing/to-buy', () => HttpResponse.json({ suppliers: [], truncated: false })))
    await link(notice, 'Ver em Compras').trigger('click')
    await waitFor(() => expect(router.currentRoute.value.name).toBe('purchasing'))
  })

  it('refuses a missing quantity without calling the API', async () => {
    const kit = use()
    const { wrapper } = await openEstoque()
    const sheet = await openRestock(wrapper, 'Tamanho: G')

    await field(sheet, 'Quantidade').setValue('0')
    await button(sheet, 'Adicionar a Compras').trigger('submit')
    await flushPromises()

    expect(sheet.text()).toContain('Informe uma quantidade maior que zero.')
    expect(kit.seen.restocks).toHaveLength(0)
  })

  it('says an item has no main supplier, and does not offer to add it', async () => {
    const kit = use({ mainSupplier: false })
    const { wrapper } = await openEstoque()
    const sheet = await openRestock(wrapper, 'Caneca branca')

    expect(sheet.text()).toContain('Este item não tem fornecedor principal. Escolha um no Catálogo.')
    expect(button(sheet, 'Adicionar a Compras').attributes('disabled')).toBeDefined()
    expect(kit.seen.restocks).toHaveLength(0)
  })

  it.each([
    ['no_main_supplier', 'Este item não tem fornecedor principal. Escolha um no Catálogo.'],
    ['restock_pending', 'Este item já tem uma reposição em Compras. Remova-a ou espere a chegada antes de repor de novo.'],
    ['stock_disabled', 'O Estoque está desligado nesta loja.'],
  ])('says what the API refused with %s', async (code, message) => {
    use({}, http.post('*/api/v1/admin/purchasing/restock-lines', () => problem(409, code, 'Recusado')))
    const { wrapper } = await openEstoque()
    const sheet = await openRestock(wrapper, 'Caneca branca')
    await button(sheet, 'Adicionar a Compras').trigger('submit')
    await flushPromises()

    expect(wrapper.text()).toContain(message)
  })

  it('keeps the Idempotency-Key of a retry of the same quantity', async () => {
    const keys: (string | null)[] = []
    use(
      {},
      http.post('*/api/v1/admin/purchasing/restock-lines', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        return keys.length === 1 ? HttpResponse.error() : HttpResponse.json({ lineId: caneca.id, stockItemId: caneca.id, catalogItemId: canecaId, name: 'Caneca branca', quantity: 1, choices: [], supplierId: caneca.id, supplierName: 'X', version: 1 }, { status: 201 })
      }),
    )
    const { wrapper } = await openEstoque()
    const sheet = await openRestock(wrapper, 'Caneca branca')

    await button(sheet, 'Adicionar a Compras').trigger('submit')
    await flushPromises()
    await button(sheet, 'Adicionar a Compras').trigger('submit')
    await flushPromises()

    expect(keys).toHaveLength(2)
    expect(keys[0]).toBe(keys[1])
  })
})

describe('Idempotency keys', () => {
  it('make a new key for a new Entrada sheet, even with the same values after a failed try', async () => {
    const keys: (string | null)[] = []
    use({}, http.post('*/api/v1/admin/inventory/entries', ({ request }) => {
      keys.push(request.headers.get('Idempotency-Key'))
      return HttpResponse.error()
    }))
    const { wrapper } = await openEstoque()

    for (let attempt = 0; attempt < 2; attempt++) {
      await button(row(wrapper, 'Caneca branca'), 'Entrada').trigger('click')
      await waitFor(() => expect(dialog(wrapper).find('.chosen').exists()).toBe(true))
      await field(dialog(wrapper), 'Quantidade').setValue('5')
      await button(dialog(wrapper), 'Registrar entrada').trigger('submit')
      await waitFor(() => expect(dialog(wrapper).get('[role=alert]').text()).toContain('Sem conexão'))
      await button(dialog(wrapper), 'Cancelar').trigger('click')
    }

    expect(keys).toHaveLength(2)
    expect(keys[0]).not.toBe(keys[1])
  })

  it('make a new key for a new Repor estoque sheet, even with the same quantity after a failed try', async () => {
    const keys: (string | null)[] = []
    use({}, http.post('*/api/v1/admin/purchasing/restock-lines', ({ request }) => {
      keys.push(request.headers.get('Idempotency-Key'))
      return HttpResponse.error()
    }))
    const { wrapper } = await openEstoque()

    for (let attempt = 0; attempt < 2; attempt++) {
      await rowAction(wrapper, 'Caneca branca', 'Repor estoque')
      await flushPromises()
      await button(dialog(wrapper), 'Adicionar a Compras').trigger('submit')
      await waitFor(() => expect(dialog(wrapper).get('[role=alert]').text()).toContain('Sem conexão'))
      await button(dialog(wrapper), 'Cancelar').trigger('click')
    }

    expect(keys).toHaveLength(2)
    expect(keys[0]).not.toBe(keys[1])
  })
})

describe('Contagem', () => {
  async function openCount() {
    const kit = use()
    const app = await openEstoque()
    await app.wrapper.get('#tab-contagem').trigger('click')
    await waitFor(() => expect(app.wrapper.find('section.count').exists()).toBe(true))
    await waitFor(() => expect(app.wrapper.text()).toContain('Caneca branca'))
    return { ...app, kit, count: app.wrapper.get('section.count') }
  }

  /** countRow finds the row of one item. */
  function countRow(count: ReturnType<VueWrapper['get']>, text: string) {
    const found = count.findAll('li.row').find((li) => li.text().includes(text))
    if (found === undefined) throw new Error(`no row with ${text}`)
    return found
  }

  it('marks the page for the workshop title size only while Contagem is shown', async () => {
    const { wrapper } = await openCount()
    const page = () => wrapper.get('section.estoque')
    expect(page().classes()).toContain('is-count')

    await wrapper.get('#tab-itens').trigger('click')
    await flushPromises()
    expect(page().classes()).not.toContain('is-count')
  })

  it('is a tab for the roles that change the stock, built at workshop sizes', async () => {
    const { wrapper, count } = await openCount()

    expect(wrapper.findAll('[role=tab]').map((tab) => tab.text())).toEqual(['Itens', 'Contagem'])
    expect(count.classes()).toContain('enc-workshop')
    // Only the title takes the workshop size: the page itself (tab row, toolbar) is not in the tier.
    expect(wrapper.get('section.estoque').classes()).toContain('is-count')
    expect(wrapper.get('section.estoque').classes()).not.toContain('enc-workshop')
    expect(count.text()).toContain('Conte o que está na prateleira. Só as diferenças viram ajustes.')
    expect(button(count, 'Salvar contagem (0 diferenças)').classes()).toContain('enc-button--primary')
    expect(count.text()).toContain('Nenhuma diferença para salvar.')
    expect(button(count, 'Salvar contagem (0 diferenças)').attributes('disabled')).toBeDefined()
  })

  it('shows every item with "Em estoque" and a field "Contado", and keeps the tab in the address', async () => {
    const { count, router } = await openCount()

    expect(router.currentRoute.value.query.tab).toBe('contagem')
    const m = countRow(count, 'Tamanho: M')
    expect(m.text()).toContain('Camiseta')
    expect(m.text()).toContain('Em estoque: 10')
    // What is reserved is named beside what is on the shelf; an item with nothing reserved says nothing of it.
    expect(m.text()).toContain('Reservado: 2')
    expect(countRow(count, 'Caneca branca').text()).not.toContain('Reservado')
    expect(field(m, 'Contado').attributes('aria-label')).toBe('Contado: Camiseta Tamanho: M')
    expect(count.findAll('li.row')).toHaveLength(3)
  })

  it('shows the difference of each counted row, and counts them on the button', async () => {
    const { count } = await openCount()

    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')
    await field(countRow(count, 'Caneca branca'), 'Contado').setValue('20')

    expect(plain(countRow(count, 'Tamanho: M').get('.delta').text())).toBe('Diferença: +2')
    expect(plain(countRow(count, 'Tamanho: G').get('.delta').text())).toBe('Diferença: −1')
    // Counted the same as the system: no difference.
    expect(countRow(count, 'Caneca branca').find('.delta').exists()).toBe(false)
    expect(button(count, 'Salvar contagem (2 diferenças)').attributes('disabled')).toBeUndefined()
    expect(count.text()).not.toContain('Nenhuma diferença para salvar.')
  })

  it('says "1 diferença" for one', async () => {
    const { count } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('11')

    expect(button(count, 'Salvar contagem (1 diferença)').exists()).toBe(true)
  })

  it('saves every counted row with the version it was read at, and says how many items were adjusted', async () => {
    const { count, kit } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')
    await field(countRow(count, 'Caneca branca'), 'Contado').setValue('20')

    await button(count, 'Salvar contagem (2 diferenças)').trigger('click')
    await flushPromises()

    expect(kit.seen.counts).toHaveLength(1)
    expect(kit.seen.counts[0]?.body).toEqual({
      lines: [
        { stockItemId: camisetaM.id, counted: 12, version: 3 },
        { stockItemId: camisetaG.id, counted: 2, version: 5 },
        { stockItemId: caneca.id, counted: 20, version: 2 },
      ],
    })
    expect(kit.seen.counts[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(count.get('[role=status]').text()).toBe('Contagem salva: 2 itens ajustados.')
    // Reads again: the new quantities, and the fields are empty for the next count.
    await waitFor(() => expect(countRow(count, 'Tamanho: M').text()).toContain('Em estoque: 12'))
    expect((field(countRow(count, 'Tamanho: M'), 'Contado').element as HTMLInputElement).value).toBe('')
  })

  it('leaves out the rows nobody counted', async () => {
    const { count, kit } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('9')

    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await flushPromises()

    expect(kit.seen.counts[0]?.body.lines).toEqual([{ stockItemId: camisetaM.id, counted: 9, version: 3 }])
    expect(count.get('[role=status]').text()).toBe('Contagem salva: 1 item ajustado.')
  })

  it('refuses a count below what is reserved before calling the API, and keeps what was typed', async () => {
    const { count, kit } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('1')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')

    await button(count, 'Salvar contagem (2 diferenças)').trigger('click')
    await flushPromises()

    expect(countRow(count, 'Tamanho: M').text()).toContain('Camiseta · Tamanho: M tem 2 reservado para pedidos. Confira a contagem.')
    expect(countRow(count, 'Tamanho: G').text()).not.toContain('reservado para pedidos')
    expect(kit.seen.counts).toHaveLength(0)
    expect((field(countRow(count, 'Tamanho: G'), 'Contado').element as HTMLInputElement).value).toBe('2')
    // The keyboard goes to the row to fix.
    expect(document.activeElement).toBe(field(countRow(count, 'Tamanho: M'), 'Contado').element)
  })

  it('refuses text that is not a whole number', async () => {
    const { count, kit } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('dez')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')

    expect(countRow(count, 'Tamanho: M').text()).toContain('Use um número inteiro de 0 a 1000000.')
    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await flushPromises()
    expect(kit.seen.counts).toHaveLength(0)
  })

  it('says which row moved meanwhile, shows its new "Em estoque" and keeps what was typed', async () => {
    const { count, kit } = await openCount()
    // Someone used an item of the order while it was counted: version 4, seven on the shelf.
    server.use(
      http.post('*/api/v1/admin/inventory/counts', () => {
        const moved = kit.stock.find((item) => item.id === camisetaM.id)
        if (moved) Object.assign(moved, { onHand: 7, available: 5, version: 4 })
        return problem(409, 'stock_moved', 'O estoque mudou', { references: [{ id: camisetaM.id, name: 'Camiseta · Tamanho: M' }] })
      }),
    )
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')

    await button(count, 'Salvar contagem (2 diferenças)').trigger('click')
    await flushPromises()

    await waitFor(() => expect(countRow(count, 'Tamanho: M').text()).toContain('mudou durante a contagem'))
    const moved = countRow(count, 'Tamanho: M')
    expect(moved.text()).toContain('O estoque de Camiseta · Tamanho: M mudou durante a contagem. Confira de novo.')
    expect(moved.text()).toContain('Em estoque: 7')
    expect((field(moved, 'Contado').element as HTMLInputElement).value).toBe('12')
    expect((field(countRow(count, 'Tamanho: G'), 'Contado').element as HTMLInputElement).value).toBe('2')
    expect(countRow(count, 'Tamanho: G').text()).not.toContain('mudou durante a contagem')
    // Nothing was saved, and the difference is now against the new quantity.
    expect(count.find('[role=status]').exists()).toBe(false)
    expect(plain(moved.get('.delta').text())).toBe('Diferença: +5')
  })

  it('sends the retry of a moved count with the new version and a new Idempotency-Key', async () => {
    const { count, kit } = await openCount()
    const calls: { key: string | null; version: number | undefined }[] = []
    server.use(
      http.post('*/api/v1/admin/inventory/counts', async ({ request }) => {
        const body = (await request.json()) as { lines: { version: number }[] }
        calls.push({ key: request.headers.get('Idempotency-Key'), version: body.lines[0]?.version })
        if (calls.length > 1) return HttpResponse.json({ adjusted: [] })
        Object.assign(kit.stock.find((item) => item.id === camisetaM.id) ?? {}, { onHand: 7, available: 5, version: 4 })
        return problem(409, 'stock_moved', 'O estoque mudou', { references: [{ id: camisetaM.id, name: 'Camiseta · Tamanho: M' }] })
      }),
    )
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await waitFor(() => expect(countRow(count, 'Tamanho: M').text()).toContain('mudou durante a contagem'))

    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await waitFor(() => expect(calls).toHaveLength(2))

    expect(calls.map((call) => call.version)).toEqual([3, 4])
    expect(calls[0]?.key).not.toBe(calls[1]?.key)
  })

  it('keeps the Idempotency-Key when a lost answer is retried with the same rows', async () => {
    const { count } = await openCount()
    const keys: (string | null)[] = []
    server.use(
      http.post('*/api/v1/admin/inventory/counts', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'))
        return keys.length === 1 ? HttpResponse.error() : HttpResponse.json({ adjusted: [] })
      }),
    )
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')

    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await waitFor(() => expect(count.get('[role=alert]').text()).toContain('Sem conexão'))
    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await waitFor(() => expect(keys).toHaveLength(2))

    expect(keys[0]).toBe(keys[1])
  })

  it('narrows the rows by the search and keeps what was typed in the rows it hides', async () => {
    const { count, kit } = await openCount()
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')

    await field(count, 'Buscar item').setValue('caneca')
    expect(count.findAll('li.row')).toHaveLength(1)
    await field(count, 'Buscar item').setValue('')
    expect((field(countRow(count, 'Tamanho: M'), 'Contado').element as HTMLInputElement).value).toBe('12')

    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await flushPromises()
    expect(kit.seen.counts[0]?.body.lines).toEqual([{ stockItemId: camisetaM.id, counted: 12, version: 3 }])
  })

  it('searches without regard to case or accents', async () => {
    const { count } = await openCount()
    await field(count, 'Buscar item').setValue('CAMISÉTA')
    expect(count.findAll('li.row')).toHaveLength(2)
    await field(count, 'Buscar item').setValue('xyz')
    expect(count.text()).toContain('Nenhum item encontrado.')
  })

  it('says Estoque is off when the count is saved after it was turned off', async () => {
    const { count, wrapper } = await openCount()
    server.use(http.post('*/api/v1/admin/inventory/counts', () => problem(409, 'stock_disabled', 'Estoque desligado')))
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await button(count, 'Salvar contagem (1 diferença)').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('O Estoque está desligado nesta loja.')
  })

  it('shows the API\'s message for a row it refused as below the reserved', async () => {
    const { count } = await openCount()
    server.use(
      http.post('*/api/v1/admin/inventory/counts', () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'Dados inválidos', status: 400, code: 'invalid', errors: [{ field: 'lines[1].counted', message: 'abaixo do reservado' }] },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    )
    // Rows are sent in list order: M, G.
    await field(countRow(count, 'Tamanho: M'), 'Contado').setValue('12')
    await field(countRow(count, 'Tamanho: G'), 'Contado').setValue('2')
    await button(count, 'Salvar contagem (2 diferenças)').trigger('click')
    await flushPromises()

    expect(countRow(count, 'Tamanho: G').text()).toContain('abaixo do reservado')
    expect(countRow(count, 'Tamanho: M').text()).not.toContain('abaixo do reservado')
  })

  it('says why a count could not be read', async () => {
    use({}, http.get('*/api/v1/admin/inventory/stock', () => problem(500, 'internal', 'Erro')))
    const { wrapper } = await openEstoque('/estoque?tab=contagem', 'O servidor não respondeu.')

    expect(button(wrapper, 'Tentar de novo').exists()).toBe(true)
  })

  it('reads the whole stock, even while Itens is filtered', async () => {
    const { wrapper, kit } = await openCount()
    await wrapper.get('#tab-itens').trigger('click')
    await waitFor(() => expect(wrapper.find('table').exists()).toBe(true))
    await field(wrapper, 'Estoque baixo').setValue(true)
    await waitFor(() => expect(wrapper.findAll('tbody tr')).toHaveLength(1))

    await wrapper.get('#tab-contagem').trigger('click')
    await waitFor(() => expect(wrapper.findAll('li.row')).toHaveLength(3))
    expect(kit.seen.lists.at(-1)?.has('low')).toBe(false)
  })
})
