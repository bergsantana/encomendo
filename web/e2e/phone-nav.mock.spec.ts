import { expect, type Page, test } from '@playwright/test'

import { expectNoSideScroll } from './support'

// The bottom navigation bar at phone size (ADR 0029, 390 x 844), with the API mocked, so it needs no stack. Like
// the other phone mock specs it runs in the `phone` project, against `vite preview`.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const today = { today: '2026-11-27', counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false }

// A screen that throws while it renders leaves `main` blank in a slow run and passes in a fast one, so every test
// also fails on a TypeError the page logged.
const thrown = new WeakMap<Page, string[]>()

async function signIn(page: Page, permissions: string[]): Promise<void> {
  const errors: string[] = []
  thrown.set(page, errors)
  page.on('pageerror', (error) => errors.push(error.message))
  page.on('console', (message) => message.type() === 'error' && message.text().includes('TypeError') && errors.push(message.text()))
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role: 'owner', permissions, memberships: [{ tenant: store, role: 'owner', status: 'active' }] }
  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', (route) => {
    const path = new URL(route.request().url()).pathname.replace('/api/v1/admin', '')
    if (path === '/today') return route.fulfill({ json: today })
    // The Compras screens read these with the real shapes, empty. A wrong shape does not fail the call: the view
    // throws while it renders (`groups` undefined) and `main` stays blank, which shows only in a slower run.
    if (path === '/purchasing/to-receive') return route.fulfill({ json: { groups: [], toBuy: [], restockToBuy: [], truncated: false } })
    if (path === '/purchasing/to-buy') return route.fulfill({ json: { suppliers: [], truncated: false } })
    if (path === '/purchasing/notices') return route.fulfill({ json: { items: [] } })
    if (path === '/purchasing/today') return route.fulfill({ json: { toSend: 0, needs: [] } })
    if (path === '/settings') return route.fulfill({ json: { statusWorkflow: { id: id(1), version: 1, key: 'lista', name: 'Lista', statuses: [] } } })
    // The other screens only passed through answer an empty list; the bar is what is under test.
    return route.fulfill({ json: { items: [], nextCursor: null, suppliers: [] } })
  })
}

const bar = (page: Page) => page.getByRole('navigation', { name: 'Navegação principal' })

test.describe('The bottom navigation bar at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`')

  test.afterEach(({ page }) => {
    expect(thrown.get(page) ?? []).toEqual([])
  })

  test('has four thumb targets at the bottom edge, the current one marked, and the page ends above it', async ({ page }) => {
    await signIn(page, ['order:read', 'purchase:write', 'catalog:read'])
    await page.goto('/hoje')

    await expect(bar(page)).toBeVisible()
    const slots = bar(page).locator('a, button')
    await expect(slots).toHaveText(['Hoje', 'Pedidos', 'Compras', 'Mais'])
    await expect(bar(page).getByRole('link', { name: 'Hoje' })).toHaveAttribute('aria-current', 'page')

    const box = await bar(page).boundingBox()
    expect(box?.y).toBeGreaterThan(0)
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBe(844)
    for (const slot of await slots.all()) {
      const size = await slot.boundingBox()
      expect(size?.height).toBeGreaterThanOrEqual(48)
      expect(size?.width).toBeCloseTo(97.5, 0)
    }
    // No shadow: it is not a floating layer.
    await expect(bar(page)).toHaveCSS('box-shadow', 'none')
    // The page leaves the bar's height free under its last line.
    const room = await page.locator('main').evaluate((main) => parseFloat(getComputedStyle(main).paddingBottom))
    expect(room).toBeGreaterThanOrEqual(box?.height ?? 0)
    await expectNoSideScroll(page)

    await bar(page).getByRole('link', { name: 'Pedidos' }).click()
    await expect(page.getByRole('heading', { name: 'Pedidos', exact: true })).toBeVisible()
    await expect(bar(page).getByRole('link', { name: 'Pedidos' })).toHaveAttribute('aria-current', 'page')
  })

  test('"Mais" opens the menu drawer and "Fechar menu" gives focus back to it', async ({ page }) => {
    await signIn(page, ['order:read'])
    await page.goto('/hoje')
    await expect(bar(page).locator('a, button')).toHaveText(['Hoje', 'Pedidos', 'Mais'])

    await bar(page).getByRole('button', { name: 'Mais' }).click()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeVisible()
    await expect(bar(page).getByRole('button', { name: 'Mais' })).toHaveAttribute('aria-expanded', 'true')

    await page.getByRole('button', { name: 'Fechar menu' }).click()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expect(bar(page).getByRole('button', { name: 'Mais' })).toBeFocused()
  })

  test('steps aside on Receber itens, which has its own bottom bar', async ({ page }) => {
    await signIn(page, ['order:read', 'purchase:write', 'receiving:write'])
    await page.goto('/compras/receber')

    await expect(page.getByRole('heading', { name: 'Receber itens' })).toBeVisible()
    await expect(bar(page)).toHaveCount(0)
  })

  test('is drawn on the Compras tabs, but not on the Receber itens tab, which has its own bottom bar', async ({ page }) => {
    await signIn(page, ['order:read', 'purchase:write', 'receiving:write'])
    await page.goto('/compras?tab=a-comprar')
    await expect(page.getByRole('heading', { name: 'Compras', exact: true })).toBeVisible()
    await expect(bar(page)).toBeVisible()

    await page.getByRole('tab', { name: 'Receber itens' }).click()
    await expect(page).toHaveURL(/tab=receber/)
    await expect(bar(page)).toHaveCount(0)

    await page.getByRole('tab', { name: 'Enviadas' }).click()
    await expect(bar(page)).toBeVisible()
  })
})
