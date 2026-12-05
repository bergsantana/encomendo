import { expect, test } from '@playwright/test'

import { mockClientesFinanceiro } from './clientes-financeiro-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// Clientes and Financeiro at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like clientes-financeiro.mock.spec.ts it
// runs against `vite preview` with the API mocked (e2e/clientes-financeiro-mock.ts).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Clientes and Financeiro at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Clientes: the creation action sits beside the heading, the search is full width, rows are cards with the name first', async ({ page }) => {
    await mockClientesFinanceiro(page)
    await page.goto('/clientes')

    const heading = page.getByRole('heading', { name: 'Clientes', level: 1 })
    const create = page.getByRole('button', { name: 'Novo cliente' })
    await expect(create).toBeVisible()
    const headingBox = await heading.boundingBox()
    const createBox = await create.boundingBox()
    expect(Math.abs((createBox?.y ?? 0) + (createBox?.height ?? 0) / 2 - ((headingBox?.y ?? 0) + (headingBox?.height ?? 0) / 2))).toBeLessThan(24)

    const search = page.getByLabel('Buscar por nome ou WhatsApp')
    const searchBox = await search.boundingBox()
    expect(searchBox?.width ?? 0).toBeGreaterThan(390 - 40)
    await expectThumbSized(48, create, search)

    const card = page.getByRole('row', { name: /Marina Azevedo/ })
    await expect(card.locator('td[data-label="WhatsApp"]')).toContainText('(92) 98800-0142')
    await expect(card.locator('td[data-label="Pedidos"]')).toHaveText('1')
    await expect(card.locator('td[data-label="Último pedido"]')).toHaveText('05/12/2026')
    await expectThumbSized(48, card.getByRole('link', { name: 'Marina Azevedo' }))
    // A long name wraps inside its card and a customer with no orders shows a dash.
    await expect(page.getByRole('row', { name: /Maria Aparecida/ }).locator('td[data-label="Último pedido"]')).toHaveText('—')
    await expectNoSideScroll(page)
  })

  test('Clientes: an empty search leaves a thumb-sized way back to the list', async ({ page }) => {
    await mockClientesFinanceiro(page)
    await page.goto('/clientes')
    const search = page.getByLabel('Buscar por nome ou WhatsApp')

    await search.fill('zzz')
    await search.press('Enter')
    const back = page.getByRole('button', { name: 'Limpar a busca' })
    await expect(back).toBeVisible()
    await expectThumbSized(48, back)
    await expectNoSideScroll(page)

    await back.click()
    await expect(page.getByRole('link', { name: 'Rafael Nogueira' })).toBeVisible()
  })

  test('Financeiro: "A receber" first, "Resultado do período" under it, cards that fit, thumb-sized dates', async ({ page }) => {
    await mockClientesFinanceiro(page, { margins: true })
    await page.goto('/financeiro')

    const balances = page.getByRole('region', { name: 'A receber' })
    const period = page.getByRole('region', { name: 'Resultado do período' })
    await expect(balances).toContainText('R$ 37,08')
    const above = await balances.boundingBox()
    const below = await period.boundingBox()
    expect((above?.y ?? 0) + (above?.height ?? 0)).toBeLessThanOrEqual(below?.y ?? 0)

    const owed = balances.getByRole('row', { name: /P-0002/ })
    await expect(owed.locator('td[data-label="Saldo"]')).toContainText('12,63')
    await expect(owed.locator('td[data-label="Entrega prevista"]')).toBeVisible()
    await expectThumbSized(48, owed.getByRole('link', { name: 'P-0002' }), period.getByLabel('Período', { exact: true }))
    await period.getByLabel('Período', { exact: true }).selectOption('custom')
    await expectThumbSized(48, period.getByLabel('De', { exact: true }), period.getByLabel('Até', { exact: true }))
    await expect(period.getByRole('row', { name: /P-0231/ }).locator('td[data-label="Margem"]')).toContainText('R$ 399,90')
    await expectNoSideScroll(page)
  })
})
