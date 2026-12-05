import { expect, type Page, test } from '@playwright/test'

import { mockPedidosHoje } from './pedidos-hoje-mock'

// The order list, Novo pedido and Hoje in the admin v2 layout at desktop size,
// against `vite preview` with the API mocked (e2e/pedidos-hoje-mock.ts). The
// phone sizes are in phone-pedidos-hoje.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

/** box is the on-screen rectangle of a locator, which must be on the page. */
async function box(page: Page, name: string, locator = page.getByRole('region', { name })) {
  const found = await locator.boundingBox()
  if (found === null) throw new Error(`${name} is not on the screen`)
  return found
}

async function fillOrder(page: Page): Promise<void> {
  await page.goto('/pedidos/novo')
  await page.getByLabel('Buscar cliente').fill('joao')
  await page.getByRole('button', { name: /João Pereira/ }).click()
  await page.getByRole('button', { name: 'Adicionar item' }).click()
  await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).first().click()
  await expect(page.getByRole('region', { name: 'Resumo' }).getByText('20/12/2026')).toBeVisible()
}

test.describe('Pedidos, Novo pedido and Hoje with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')
  test.use({ viewport: { width: 1440, height: 960 } })

  test('Pedidos keeps the search and "Novo pedido" on the ground and the tabs and the table on one sheet', async ({ page }) => {
    await mockPedidosHoje(page)
    await page.goto('/pedidos')

    const table = page.getByRole('table', { name: 'Pedidos da loja' })
    await expect(table.getByRole('columnheader')).toHaveText(['Pedido', 'Cliente', 'Status', 'Entrega prevista', 'Itens prontos', 'Total'])
    const tabs = await box(page, 'tabs', page.getByRole('tablist', { name: 'Pedidos por status' }))
    const grid = await box(page, 'table', table)
    const search = await box(page, 'search', page.getByRole('search'))
    expect(tabs.y).toBeGreaterThan(search.y + search.height)
    expect(grid.y).toBeGreaterThan(tabs.y + tabs.height)
    // The late order says so in words beside its status, and the store page order carries its tag.
    await expect(table.getByRole('row', { name: /P-0232/ }).getByText('Atrasada')).toBeVisible()
    await expect(table.getByRole('row', { name: /P-0233/ }).getByText('Da loja')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Novo pedido' })).toHaveCount(1)
  })

  test('Novo pedido has one sheet per group, and "Resumo" sticks beside them with the main button under it', async ({ page }) => {
    await mockPedidosHoje(page)
    await fillOrder(page)

    for (const group of ['Cliente', 'Itens']) await expect(page.getByRole('heading', { name: group, exact: true })).toBeVisible()
    await expect(page.getByText('Entrega', { exact: true }).first()).toBeVisible()
    const summary = await box(page, 'Resumo', page.getByRole('region', { name: 'Resumo' }))
    const customer = await box(page, 'Cliente', page.getByRole('heading', { name: 'Cliente', exact: true }))
    expect(summary.x).toBeGreaterThan(customer.x + 400)
    const main = await box(page, 'main button', page.getByRole('button', { name: 'Salvar e enviar ao cliente' }))
    expect(main.y).toBeGreaterThan(summary.y + summary.height)
    expect(main.x).toBeGreaterThanOrEqual(summary.x - 1)

    // It stays in view while the form is scrolled.
    await page.getByRole('button', { name: 'Adicionar item' }).scrollIntoViewIfNeeded()
    await page.mouse.wheel(0, 600)
    await expect(page.getByRole('region', { name: 'Resumo' })).toBeInViewport()
  })

  test('below the two-column width Novo pedido stacks, with "Resumo" before the buttons', async ({ page }) => {
    await page.setViewportSize({ width: 1000, height: 900 })
    await mockPedidosHoje(page)
    await fillOrder(page)

    const summary = await box(page, 'Resumo', page.getByRole('region', { name: 'Resumo' }))
    const terms = await box(page, 'Valores', page.getByText('Valores', { exact: true }))
    const main = await box(page, 'main button', page.getByRole('button', { name: 'Salvar e enviar ao cliente' }))
    expect(summary.y).toBeGreaterThan(terms.y)
    expect(main.y).toBeGreaterThan(summary.y + summary.height)
  })

  test('Hoje starts with the work, gives each order alert its promised date, and puts the counts after it', async ({ page }) => {
    await mockPedidosHoje(page)
    await page.goto('/hoje')

    // The entry's link is named by the order and the customer; the delivery table's link is the bare number.
    const late = page.getByRole('link', { name: /P-0232 Carlos/ })
    await expect(late).toContainText('2 itens estão atrasados.')
    await expect(late).toContainText('Entrega 10/12/2026')
    await expect(late).toContainText('Resolver')
    await expect(late).toHaveAttribute('href', /\/pedidos\//)
    const counts = await box(page, 'counts', page.getByRole('region', { name: 'Resumo do dia' }))
    const work = await box(page, 'work', page.getByRole('heading', { name: 'Precisa de você' }))
    expect(counts.x).toBeGreaterThan(work.x + 600)
    await expect(page.getByRole('link', { name: 'Compras a enviar 4' })).toBeVisible()
  })

  test('a quiet day says so, and a role that does not buy has no purchasing', async ({ page }) => {
    await mockPedidosHoje(page, { day: 'quiet', role: 'staff' })
    await page.goto('/hoje')

    await expect(page.getByText('Nada precisa de você agora.')).toBeVisible()
    await expect(page.getByText('Nenhuma entrega prevista.')).toBeVisible()
    await expect(page.getByRole('link', { name: /Compras a enviar/ })).toHaveCount(0)
  })
})
