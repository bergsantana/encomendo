import { expect, test, type Page } from '@playwright/test'

import { expectFontAtLeast, placeOrderOf, seedInHouseItem, seedStockItem, seedSupplier, updateSettings } from './m6-support'
import { apiSession, createStore, expectNoSideScroll, expectSheetFits, expectThumbSized, mailpitUrl, openMenu, signUp, unique } from './support'

// Estoque and Produção at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch, against the real stack
// (`make stack-up`, E2E_BASE_URL). The Estoque list is cards, an Entrada is a
// full-screen sheet, and Contagem is a workshop screen. The Produção board
// shows one column at a time with the columns as tabs, and a card move updates
// the column; the board is a workshop screen too: 18 px text, 56 px targets
// and a 64 px main move. This run signs up one account only (the API allows 10
// sign-ups an hour per IP, ADR 0021; see admin.spec.ts).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Estoque and Produção at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  /** goTo opens a menu entry through the drawer and checks the drawer closed. */
  async function goTo(page: Page, entry: string, heading: string): Promise<void> {
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: entry, exact: true }).click()
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
  }

  const camiseta = 'Camiseta lisa'
  const mesa = 'Mesa de jantar'

  test('an owner stocks and counts a variation, and moves a job through the board', async ({ page, request }) => {
    const owner = unique('fonem6')

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'M6 Fone', owner.slug)
    const api = await apiSession(request, owner.email)
    await updateSettings(api, { stockEnabled: true, productionEnabled: true })
    const supplier = await seedSupplier(api, 'Malharia Norte')
    await seedStockItem(api, supplier, { name: camiseta, priceCents: 8000, options: [{ name: 'Tamanho', splitsStock: true, choices: ['M', 'G'] }] })
    const table = await seedInHouseItem(api, { name: mesa, priceCents: 120000 }, 6)
    await placeOrderOf(api, [{ itemId: table.id, quantity: 2 }], owner.slug, true)
    await page.reload()

    // Estoque: empty, then an Entrada in a full-screen sheet.
    await goTo(page, 'Estoque', 'Estoque')
    await expect(page.getByText('Nenhum item em estoque ainda. Use Entrada para registrar o que você tem.')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Entrada', exact: true }), page.getByRole('tab', { name: 'Itens' }), page.getByRole('tab', { name: 'Contagem' }), page.getByLabel('Buscar item'))
    await page.getByRole('button', { name: 'Entrada', exact: true }).click()
    const entry = await expectSheetFits(page, 'Entrada', ['Registrar entrada', 'Cancelar'])
    await entry.getByLabel('Item', { exact: true }).fill('Camiseta')
    await entry.getByRole('button', { name: camiseta }).click()
    await expectThumbSized(48, entry.getByLabel('Tamanho'), entry.getByLabel('Quantidade'), entry.getByLabel('Observação'), entry.getByRole('button', { name: 'Registrar entrada' }), entry.getByRole('button', { name: 'Trocar item' }))
    await entry.getByLabel('Tamanho').selectOption({ label: 'M' })
    await entry.getByLabel('Quantidade').fill('12')
    await entry.getByRole('button', { name: 'Registrar entrada' }).click()
    await expect(page.getByRole('status').filter({ hasText: `Entrada registrada: 12× ${camiseta} · Tamanho: M.` })).toBeVisible()
    await expect(entry).toBeHidden()

    // The list is a card per item de estoque, with its numbers named and thumb-sized actions.
    const card = page.locator('tbody tr', { hasText: 'Tamanho: M' })
    await expect(card).toHaveCSS('display', 'flex')
    await expect(card.locator('td[data-label="Em estoque"]')).toHaveText('12')
    for (const label of ['Em estoque', 'Reservado', 'Disponível', 'Mínimo']) await expect(card.locator(`td[data-label="${label}"]`), label).toHaveCount(1)
    await expectNoSideScroll(page)
    await expectThumbSized(48, ...(await card.getByRole('button').all()))

    // Ajustar is a full-screen sheet with its buttons on screen.
    await card.getByRole('button', { name: /^Ajustar/ }).click()
    const adjust = await expectSheetFits(page, 'Ajustar', ['Salvar ajuste', 'Cancelar'])
    await expectThumbSized(48, adjust.getByLabel('Nova quantidade em estoque'), adjust.getByLabel('Motivo'), adjust.getByRole('button', { name: 'Salvar ajuste' }), adjust.getByRole('button', { name: 'Cancelar' }))
    await adjust.getByRole('button', { name: 'Cancelar' }).click()
    await expect(adjust).toBeHidden()

    // Contagem is the workshop screen: 18 px text, 56 px targets and a 64 px "Salvar contagem".
    await page.getByRole('tab', { name: 'Contagem' }).click()
    const count = page.locator('section.count')
    await expect(count.getByText('Conte o que está na prateleira. Só as diferenças viram ajustes.')).toBeVisible()
    await expect(count).toHaveClass(/enc-workshop/)
    await expectNoSideScroll(page)
    const counted = count.locator('li.row', { hasText: 'Tamanho: M' })
    await counted.getByLabel('Contado').fill('11')
    await expect(counted.getByText('−1')).toBeVisible()
    const save = count.getByRole('button', { name: 'Salvar contagem (1 diferença)' })
    await expectThumbSized(56, counted.getByLabel('Contado'), count.getByLabel('Buscar item'), save)
    const main = await save.evaluate((node) => ({ height: node.getBoundingClientRect().height, size: Number.parseFloat(getComputedStyle(node).fontSize) }))
    expect(main.height, 'Salvar contagem is 64 px tall').toBeGreaterThanOrEqual(64)
    expect(main.size, 'Salvar contagem text size in px').toBeGreaterThanOrEqual(18)
    await expectFontAtLeast(18, count.getByText('Conte o que está na prateleira. Só as diferenças viram ajustes.'), counted.getByText('Em estoque: 12'))
    await expect(save).toBeInViewport({ ratio: 1 })
    await save.click()
    await expect(count.getByRole('status').filter({ hasText: 'Contagem salva: 1 item ajustado.' })).toBeVisible()
    await expect(counted.getByText('Em estoque: 11')).toBeVisible()

    // Produção: one column at a time, the columns are tabs.
    await goTo(page, 'Produção', 'Produção')
    await expectNoSideScroll(page)
    await expect(page.locator('section.producao')).toHaveClass(/enc-workshop/)
    const tabs = page.getByRole('tablist', { name: 'Colunas do quadro' })
    await expect(tabs).toBeVisible()
    await expect(tabs.getByRole('tab')).toHaveCount(3)
    await expectThumbSized(56, ...(await tabs.getByRole('tab').all()))
    await expect(tabs.getByRole('tab', { name: /^Na fila/ })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('article')).toHaveCount(1)
    const job = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(job.getByText('Sem responsável')).toBeVisible()
    await expectThumbSized(56, page.getByLabel('Todos', { exact: true }), page.getByLabel('Minhas', { exact: true }), page.getByRole('tab', { name: 'Quadro' }), page.getByRole('tab', { name: 'Semanas' }), job.getByRole('button', { name: /^Escolher responsável/ }))
    await expectFontAtLeast(18, job.getByRole('heading', { name: `2× ${mesa}` }), job.getByText(/^Previsto: /), job.getByText(/^Precisa chegar até /))
    // The main move is 64 px tall, 18 px text.
    const start = job.getByRole('button', { name: /^Iniciar/ })
    const move = await start.evaluate((node) => ({ height: node.getBoundingClientRect().height, size: Number.parseFloat(getComputedStyle(node).fontSize) }))
    expect(move.height, 'Iniciar is 64 px tall').toBeGreaterThanOrEqual(64)
    expect(move.size, 'Iniciar text size in px').toBeGreaterThanOrEqual(18)

    // A card move: the job leaves Na fila, and the next tab shows it.
    await start.click()
    await expect(page.getByRole('status').filter({ hasText: `${mesa} em Em produção.` })).toBeVisible()
    await expect(page.getByRole('article')).toHaveCount(0)
    const stage = tabs.getByRole('tab', { name: /^Em produção/ })
    await expect(stage).toContainText('1')
    await stage.click()
    const inStage = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(inStage).toBeVisible()
    await expectNoSideScroll(page)
    const done = inStage.getByRole('button', { name: /^Tudo certo/ })
    const last = await done.evaluate((node) => node.getBoundingClientRect().height)
    expect(last, 'Tudo certo is 64 px tall').toBeGreaterThanOrEqual(64)
    await done.click()
    await expect(page.getByRole('status').filter({ hasText: `${mesa} pronto.` })).toBeVisible()
    await tabs.getByRole('tab', { name: /^Pronto/ }).click()
    await expect(page.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()
    await expectNoSideScroll(page)
  })
})
