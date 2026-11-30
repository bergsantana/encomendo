import { expect, test, type APIRequestContext } from '@playwright/test'

import { joinTeam, seedActivityStore } from './m8-support'
import { apiSession, mailpitUrl, openMenu, password } from './support'

// Atividade da loja against the real stack (see admin.spec.ts for how to run
// it), at desktop width; the phone twin is phone-atividade.spec.ts. The
// writes are real: an item, a price and a cost change, an order and its
// sinal, made through the API so each lands in the audit log. The Dono reads
// the cost fields, the Admin reads the same entries without them, and a
// Funcionário has no menu entry and is sent away from the route. The words
// come from docs/product/design-document.md, "Milestone 8 screens".
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Atividade against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('the Dono reads who changed what, with the cost fields', async ({ page, request }) => {
    const store = await seedActivityStore(page, request)

    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade', exact: true }).click()
    await expect(page).toHaveURL(/\/atividade$/)
    await expect(page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
    await expect(page.getByText('Quem mudou o quê na loja nos últimos 12 meses.')).toBeVisible()
    await expect(page.getByRole('heading', { level: 2, name: 'Hoje' })).toBeVisible()

    // The writes are named, newest first, with the area and the time.
    const order = page.getByRole('listitem').filter({ hasText: `Elisa Prado alterou o pedido ${store.orderNumber}` })
    await expect(order).toContainText('Pedidos')
    await expect(order).toContainText(/\d{2}:\d{2}/)
    await expect(page.getByText(`Elisa Prado criou o pedido ${store.orderNumber}`)).toBeVisible()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeVisible()
    await expect(page.getByText('Elisa Prado criou o fornecedor Escapes do Sul')).toBeVisible()

    // The sinal is one entry: the amount confirmed and the payment, in the store's words.
    await order.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(order.getByText(/Sinal confirmado: vazio → R\$\s245,00/)).toBeVisible()
    await expect(order.getByText(/Pagamento de R\$\s245,00 \(Pix\): Tipo: Sinal/)).toBeVisible()

    // The price change shows from and to; the cost change shows the cost, which only the Dono reads.
    const changes = page.getByRole('listitem').filter({ hasText: `Elisa Prado alterou o item ${store.item.name}` })
    await expect(changes).toHaveCount(2)
    for (const entry of await changes.all()) await entry.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(changes.getByText(/Preço: R\$\s450,00 → R\$\s490,00/)).toBeVisible()
    await expect(changes.getByText(/Fornecedor principal: Custo: R\$\s280,00/).first()).toBeVisible()
    await expect(changes.getByText(/Fornecedor principal: Custo: R\$\s300,00/)).toBeVisible()
    const created = page.getByRole('listitem').filter({ hasText: `Elisa Prado criou o item ${store.item.name}` })
    await created.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(created.getByText(/Fornecedor principal: Custo: R\$\s280,00/)).toBeVisible()
  })

  test('the filters narrow the real log, and "Limpar filtros" brings it back', async ({ page, request }) => {
    const store = await seedActivityStore(page, request)
    await page.goto('/atividade')
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeVisible()

    await page.getByLabel('Área').selectOption({ label: 'Pedidos' })
    await expect(page.getByText(`Elisa Prado criou o pedido ${store.orderNumber}`)).toBeVisible()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeHidden()

    await page.getByLabel('Área').selectOption({ label: 'Estoque' })
    await expect(page.getByText('Nada encontrado com estes filtros.')).toBeVisible()

    await page.getByLabel('Pessoa').selectOption({ label: 'Elisa Prado' })
    await page.getByRole('button', { name: 'Limpar filtros' }).click()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeVisible()
    await expect(page.getByText('Nada encontrado com estes filtros.')).toBeHidden()
  })

  test('an Admin reads the same entries and never a cost field; a Funcionário has no Atividade', async ({ page, request, browser }) => {
    const store = await seedActivityStore(page, request)
    const admin = await joinTeam(browser, request, store.api, { name: 'Davi Rocha', email: `admin-${store.owner.slug}@e2e.test`, role: 'admin' })
    const staff = await joinTeam(browser, request, store.api, { name: 'Bia Nunes', email: `staff-${store.owner.slug}@e2e.test`, role: 'staff' })
    try {
      // The Admin: the menu entry, the entries, and what the Dono reads minus every cost.
      await openMenu(admin.page)
      await admin.page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade', exact: true }).click()
      await expect(admin.page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
      const changed = admin.page.getByRole('listitem').filter({ hasText: `Elisa Prado alterou o item ${store.item.name}` })
      await expect(changed.first()).toBeVisible()
      await expect(admin.page.getByText(`Elisa Prado criou o pedido ${store.orderNumber}`)).toBeVisible()
      for (const entry of await admin.page.getByRole('button', { name: 'Ver alterações' }).all()) await entry.click()
      // The price is not a cost: it stays. The supplier's cost and any price paid never reach the Admin.
      await expect(changed.getByText(/Preço: R\$\s450,00 → R\$\s490,00/)).toBeVisible()
      await expect(changed.getByText(/Prazo do fornecedor \(dias\): 5/).first()).toBeVisible()
      await expect(admin.page.getByText(/Custo|Preço pago/)).toHaveCount(0)
      await expect(admin.page.getByText(/280,00|300,00/)).toHaveCount(0)

      // The API says the same to the Admin: no cost field in any entry.
      const adminApi = await apiSession(request, admin.email)
      const log = await adminApi.send<{ items: unknown[] }>('GET', '/api/v1/admin/audit?limit=100')
      expect(log.items.length).toBeGreaterThan(0)
      expect(JSON.stringify(log), 'a cost field in the Admin\'s audit').not.toMatch(/cost_cents|"Custo"|Preço pago/)

      // The Funcionário: no menu entry, the route sends them to Hoje, and the API refuses.
      await openMenu(staff.page)
      await expect(staff.page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade', exact: true })).toHaveCount(0)
      await staff.page.goto('/atividade')
      await expect(staff.page).toHaveURL(/\/hoje$/)
      await expect(staff.page.getByRole('heading', { name: 'Hoje' })).toBeVisible()
      await expect(staff.page.getByRole('heading', { name: 'Atividade da loja' })).toHaveCount(0)
      await expectAuditRefused(request, staff.email)
    } finally {
      await admin.context.close()
      await staff.context.close()
    }
  })
})

/** expectAuditRefused signs `email` in through the API and checks GET /admin/audit answers 403: the route's guard only hides the screen, the API is the authority. */
async function expectAuditRefused(request: APIRequestContext, email: string): Promise<void> {
  const admin = new URL(process.env.E2E_BASE_URL ?? '')
  const base = `http://127.0.0.1:${admin.port}`
  const headers = { 'content-type': 'application/json', host: admin.host }
  const login = await request.post(`${base}/auth/login`, { headers, data: { email, password } })
  expect(login.status(), 'API login').toBe(200)
  const token = ((await login.json()) as { accessToken: string }).accessToken
  const refused = await request.get(`${base}/api/v1/admin/audit`, { headers: { ...headers, authorization: `Bearer ${token}` } })
  expect(refused.status(), 'a Funcionário reading the audit').toBe(403)
}
