import { expect, test } from '@playwright/test'

import { mockClientesFinanceiro } from './clientes-financeiro-mock'

// Clientes and Financeiro at desktop size (admin v2: docs/design/admin-ui-v2). Against
// `vite preview` with the API mocked (e2e/clientes-financeiro-mock.ts), so it runs in CI
// with no stack. The phone sizes are in phone-clientes-financeiro.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Clientes and Financeiro with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Clientes: "Novo cliente" in the header, the search above the table, the name as the way in', async ({ page }) => {
    await mockClientesFinanceiro(page)
    await page.goto('/clientes')

    await expect(page.getByRole('heading', { name: 'Clientes', level: 1 })).toBeVisible()
    const header = page.locator('header.enc-page-header')
    await expect(header.getByRole('button', { name: 'Novo cliente' })).toBeVisible()
    const search = page.getByLabel('Buscar por nome ou WhatsApp')
    const table = page.getByRole('table', { name: 'Clientes da loja' })
    const searchBox = await search.boundingBox()
    const tableBox = await table.boundingBox()
    expect(searchBox?.y ?? 0).toBeLessThan(tableBox?.y ?? 0)

    const row = page.getByRole('row', { name: /Marina Azevedo/ })
    await expect(row).toContainText('(92) 98800-0142')
    await expect(row.locator('td[data-label="Pedidos"]')).toHaveText('1')
    await expect(row.locator('td[data-label="Último pedido"]')).toHaveText('05/12/2026')
    // A customer with no orders and a very long name stays readable in its row.
    const long = page.getByRole('row', { name: /Maria Aparecida/ })
    await expect(long.locator('td[data-label="Último pedido"]')).toHaveText('—')
    const longBox = await long.boundingBox()
    expect(longBox?.width ?? 0).toBeLessThanOrEqual(tableBox?.width ?? 0)

    await page.getByRole('link', { name: 'Marina Azevedo' }).click()
    const drawer = page.getByRole('dialog', { name: 'Cliente' })
    await expect(drawer.getByRole('heading', { name: 'Pedidos deste cliente' })).toBeVisible()
    await expect(page).toHaveURL(/\/clientes\/0190f3c4/)
  })

  test('Clientes: an empty search offers "Limpar a busca", which brings the whole list back', async ({ page }) => {
    const mock = await mockClientesFinanceiro(page)
    await page.goto('/clientes')
    const search = page.getByLabel('Buscar por nome ou WhatsApp')

    await search.fill('zzz')
    await search.press('Enter')
    await expect(page.getByText('Nenhum cliente encontrado.')).toBeVisible()

    await page.getByRole('button', { name: 'Limpar a busca' }).click()
    await expect(page.getByRole('link', { name: 'Rafael Nogueira' })).toBeVisible()
    await expect(search).toHaveValue('')
    await expect(search).toBeFocused()
    expect(mock.lists.at(-1)?.searchParams.has('q')).toBe(false)
  })

  test('Clientes: a Visualizador reads the list with no "Novo cliente"', async ({ page }) => {
    await mockClientesFinanceiro(page, { role: 'viewer' })
    await page.goto('/clientes')

    await expect(page.getByRole('link', { name: 'Marina Azevedo' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Novo cliente' })).toHaveCount(0)
  })

  test('Financeiro: "A receber" on the left, "Resultado do período" on the right with the dates inside it', async ({ page }) => {
    await mockClientesFinanceiro(page)
    await page.goto('/financeiro')

    const balances = page.getByRole('region', { name: 'A receber' })
    const period = page.getByRole('region', { name: 'Resultado do período' })
    await expect(balances).toContainText('Saldos dos pedidos ativos.')
    await expect(balances).toContainText('R$ 37,08')
    await expect(balances).toContainText('2 pedidos com saldo')
    await expect(period.getByLabel('Período', { exact: true })).toBeVisible()
    await expect(period.getByRole('region', { name: 'Recebido no período' })).toContainText('Nenhum pagamento neste período.')
    await expect(period.getByRole('region', { name: 'Margem dos pedidos entregues' })).toContainText('Nenhum pedido entregue neste período.')

    const left = await balances.boundingBox()
    const right = await period.boundingBox()
    expect(left?.x ?? 0).toBeLessThan(right?.x ?? 0)
    expect(left?.width ?? 0).toBeGreaterThan(right?.width ?? 0)
  })

  test('Financeiro: choosing another period reads again and moves only the period report', async ({ page }) => {
    const mock = await mockClientesFinanceiro(page, { margins: true })
    await page.goto('/financeiro')
    const balances = page.getByRole('region', { name: 'A receber' })
    const period = page.getByRole('region', { name: 'Resultado do período' })
    await expect(period.getByRole('region', { name: 'Margem dos pedidos entregues' })).toContainText('P-0231')

    await period.getByLabel('Período', { exact: true }).selectOption('custom')
    await period.getByLabel('De', { exact: true }).fill('2026-11-01')
    await period.getByLabel('Até', { exact: true }).fill('2026-11-30')

    await expect.poll(() => mock.summaries.at(-1)?.searchParams.get('to')).toBe('2026-11-30')
    await expect(balances).toContainText('R$ 37,08')
    // The margins table fits its sheet, or scrolls inside it, never the page.
    const sheet = await period.boundingBox()
    const table = await period.getByRole('table', { name: 'Pedidos entregues no período' }).boundingBox()
    expect((table?.x ?? 0) + (table?.width ?? 0)).toBeLessThanOrEqual((sheet?.x ?? 0) + (sheet?.width ?? 0))
  })

  test('Financeiro: under 1100 px the sheets stack, "A receber" first', async ({ page }) => {
    await mockClientesFinanceiro(page)
    await page.setViewportSize({ width: 1000, height: 800 })
    await page.goto('/financeiro')
    await expect(page.getByRole('region', { name: 'Resultado do período' }).getByRole('region', { name: 'Recebido no período' })).toBeVisible()

    const above = await page.getByRole('region', { name: 'A receber' }).boundingBox()
    const below = await page.getByRole('region', { name: 'Resultado do período' }).boundingBox()
    expect(above?.y ?? 0).toBeLessThan(below?.y ?? 0)
    expect(above?.x).toBeCloseTo(below?.x ?? -1, 0)
  })
})
