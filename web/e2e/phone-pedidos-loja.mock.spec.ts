import { expect, test } from '@playwright/test'

import { encomendaMontagem, orderAsAdmin, orderSummary, settingsUsing } from '../apps/admin/src/testing/orders'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// The orders made on the store page (milestone 7) at phone size (ADR 0029), in
// the `phone` project of playwright.config.ts: the "Da loja" tag and filter on
// Pedidos, and the store block of the order screen with "Desvincular da conta
// do cliente". Against `vite preview` with the API mocked, using the fixtures
// of the admin's own tests, so it needs no stack.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const session = {
  accessToken: 'e2e-access',
  tokenType: 'Bearer',
  expiresIn: 900,
  user: { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' },
  tenant: store,
  role: 'admin',
  permissions: ['order:read', 'order:write', 'order:manage'],
  memberships: [{ tenant: store, role: 'admin', status: 'active' }],
}

test.describe('Store page orders at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`')

  test('Pedidos tags the store page order and filters by it, in cards that fit the screen', async ({ page }) => {
    const fromStore = orderSummary(encomendaMontagem, 'aguardando_sinal', { id: id(0x270), number: 'P-0270', origin: 'store' })
    const byTeam = orderSummary(encomendaMontagem, 'comprando', { id: id(0x271), number: 'P-0271', origin: 'admin' })
    await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
    await page.route('**/api/v1/admin/**', (route) => {
      const url = new URL(route.request().url())
      const path = url.pathname.replace('/api/v1/admin', '')
      if (path === '/settings') return route.fulfill({ json: settingsUsing(encomendaMontagem) })
      if (path === '/orders') return route.fulfill({ json: { items: url.searchParams.get('origin') === 'store' ? [fromStore] : [fromStore, byTeam] } })
      return route.fulfill({ status: 404, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title: 'Não achei', status: 404, code: 'not_found' }) })
    })
    await page.goto('/pedidos')

    const rows = page.locator('tbody tr')
    await expect(rows).toHaveCount(2)
    await expect(rows.first().getByText('Da loja', { exact: true })).toBeVisible()
    await expect(rows.nth(1).getByText('Da loja', { exact: true })).toHaveCount(0)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Da loja', { exact: true }), page.getByLabel('Só com alerta'))

    await page.getByLabel('Da loja', { exact: true }).check()
    await expect(rows).toHaveCount(1)
    await expect(page).toHaveURL(/origin=store/)
    await expectNoSideScroll(page)
  })

  test('the order screen shows the store block, and Desvincular is a sheet with its buttons on screen', async ({ page }) => {
    let order = orderAsAdmin(encomendaMontagem, 'aguardando_sinal', {
      origin: 'store',
      clientLinked: true,
      sourcingPending: true,
      createdAt: '2026-11-28T15:00:00Z',
      contact: { name: 'Ana Souza', email: 'ana@exemplo.com.br', note: 'Pode ligar depois das 18h', differsFromCustomer: true },
    })
    const unlinked: unknown[] = []
    await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
    await page.route('**/api/v1/admin/**', async (route) => {
      const path = new URL(route.request().url()).pathname.replace('/api/v1/admin', '')
      if (path === '/settings') return route.fulfill({ json: settingsUsing(encomendaMontagem) })
      if (path === `/orders/${order.id}`) return route.fulfill({ json: order })
      if (path === `/orders/${order.id}/history`) return route.fulfill({ json: { items: [] } })
      if (path === `/orders/${order.id}/unlink-client`) {
        unlinked.push(route.request().postDataJSON())
        order = { ...order, clientLinked: false, version: order.version + 1 }
        return route.fulfill({ json: { order, trackingUrl: 'https://altarpm.encomendo.com.br/p/novo', whatsappUrl: 'https://wa.me/5592991234567?text=link' } })
      }
      if (path.startsWith('/purchasing/orders/')) return route.fulfill({ json: { items: [] } })
      return route.fulfill({ status: 404, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title: 'Não achei', status: 404, code: 'not_found' }) })
    })
    await page.goto(`/pedidos/${order.id}`)

    // On a phone the promise and the next step come first: the client's note stays in view, the rest is one tap away (admin v2).
    await expect(page.getByRole('region', { name: 'Cliente' }).getByText('Pode ligar depois das 18h')).toBeVisible()
    const details = page.getByText('Dados da conta e do pedido')
    await expectThumbSized(48, details)
    await details.click()
    const block = page.getByLabel('Pedido da loja')
    await expect(block.getByText('Feito pela página da loja em 28/11/2026')).toBeVisible()
    await expect(block.getByText('Pedido feito como Ana Souza')).toBeVisible()
    await expect(block.getByText('Na conta do cliente')).toBeVisible()
    await expect(page.getByText('Fornecedor e custo são fixados no sinal.')).toBeVisible()
    await expectNoSideScroll(page)

    await expectThumbSized(48, block.getByRole('button', { name: 'Desvincular da conta do cliente' }))
    await block.getByRole('button', { name: 'Desvincular da conta do cliente' }).click()
    const sheet = await expectSheetFits(page, 'Desvincular?', ['Desvincular', 'Voltar'])
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Desvincular', exact: true }), sheet.getByRole('button', { name: 'Voltar' }))
    await sheet.getByRole('button', { name: 'Desvincular', exact: true }).click()

    await expect(page.getByText('Pedido desvinculado. Envie o link novo ao cliente.')).toBeVisible()
    const send = page.getByRole('link', { name: 'Enviar pelo WhatsApp' })
    await expect(send).toHaveAttribute('href', 'https://wa.me/5592991234567?text=link')
    await expectThumbSized(48, send)
    await expect(block.getByText('Na conta do cliente')).toHaveCount(0)
    expect(unlinked).toHaveLength(1)
    await expectNoSideScroll(page)
  })
})
