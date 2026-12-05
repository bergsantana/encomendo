import { expect, test } from '@playwright/test'

import { fixClock, mockActivity } from './atividade-mock'

// Atividade and Minha conta at desktop size, against `vite preview` with the
// API mocked (e2e/atividade-mock.ts, written from docs/api/openapi.yaml), so
// this spec runs in CI with no stack. The phone sizes are in
// phone-atividade.mock.spec.ts. The browser's clock is fixed at 15:00 on
// 2026-11-29 in São Paulo, so "Hoje" and "Ontem" are the same days every run.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Atividade with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test.beforeEach(async ({ page }) => {
    await fixClock(page)
  })

  test('the owner finds it between Equipe and Configurações and reads the log by day', async ({ page }) => {
    await mockActivity(page, { permissions: ['order:read', 'members:manage', 'audit:read', 'settings:write'] })
    await page.goto('/atividade')

    const menu = page.getByRole('navigation', { name: 'Menu principal' })
    await expect(menu.getByRole('link', { name: 'Atividade' })).toBeVisible()
    const entries = (await menu.getByRole('link').allTextContents()).map((text) => text.trim())
    expect(entries.indexOf('Atividade')).toBe(entries.indexOf('Equipe') + 1)
    expect(entries.indexOf('Configurações')).toBe(entries.indexOf('Atividade') + 1)

    await expect(page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
    await expect(page.getByText('Quem mudou o quê na loja nos últimos 12 meses.')).toBeVisible()
    await expect(page.getByRole('heading', { level: 2 })).toHaveText(['Hoje', 'Ontem', '03/11/2026', '02/11/2026'])
    const first = page.getByRole('listitem').filter({ hasText: 'Ana Souza alterou o pedido P-0231' })
    await expect(first).toContainText('14:32')
    await expect(first).toContainText('Pedidos')
    await expect(page.getByText('O sistema alterou o pedido P-0232')).toBeVisible()
    await expect(page.getByText('A página da loja criou o pedido P-0200')).toBeVisible()
  })

  test('"Ver alterações" opens one line per field, in the store\'s words', async ({ page }) => {
    await mockActivity(page)
    await page.goto('/atividade')

    const order = page.getByRole('listitem').filter({ hasText: 'Ana Souza alterou o pedido P-0231' })
    await order.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(order.getByText('Situação: A comprar → Comprado')).toBeVisible()
    await expect(order.getByText('Pagamento de R$ 300,00 (Pix): Anulado: Não → Sim')).toBeVisible()

    const item = page.getByRole('listitem').filter({ hasText: 'Ana Souza criou o item Guidão baixo' })
    await item.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(item.getByText('Preço: R$ 300,00')).toBeVisible()
    await expect(item.getByText('Observação: vazio')).toBeVisible()

    const settings = page.getByRole('listitem').filter({ hasText: 'Ana Souza alterou as configurações' })
    await settings.getByRole('button', { name: 'Ver alterações' }).click()
    await expect(settings.getByText('Dias de Montagem: 3 → 5')).toBeVisible()
  })

  test('the filters narrow the list, and "Limpar filtros" brings it back', async ({ page }) => {
    const mock = await mockActivity(page)
    await page.goto('/atividade')
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()

    await page.getByLabel('Área').selectOption({ label: 'Pedidos' })
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeHidden()
    await expect(page.getByText('O sistema alterou o pedido P-0232')).toBeVisible()
    expect(mock.audit.at(-1)?.get('area')).toBe('pedidos')

    await page.getByLabel('Pessoa').selectOption({ label: 'O sistema' })
    await expect(page.getByText('Ana Souza alterou o pedido P-0231')).toBeHidden()
    await expect(page.getByText('O sistema alterou o pedido P-0232')).toBeVisible()
    expect(mock.audit.at(-1)?.get('actorKind')).toBe('system')

    await page.getByLabel('Área').selectOption({ label: 'Estoque' })
    await expect(page.getByText('Nada encontrado com estes filtros.')).toBeVisible()

    await page.getByRole('button', { name: 'Limpar filtros' }).click()
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()
    expect(mock.audit.at(-1)?.has('area')).toBe(false)
  })

  test('"Carregar mais" reads the next page with the cursor', async ({ page }) => {
    const mock = await mockActivity(page, { pageSize: 2 })
    await page.goto('/atividade')
    await expect(page.getByText('O sistema alterou o pedido P-0232')).toBeVisible()
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeHidden()

    await page.getByRole('button', { name: 'Carregar mais' }).click()
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()
    expect(mock.audit.at(-1)?.get('cursor')).toBe('2')

    await page.getByRole('button', { name: 'Carregar mais' }).click()
    await expect(page.getByText('Ana Souza alterou as configurações')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Carregar mais' })).toBeHidden()
  })

  test('a role without audit:read has no entry and no screen', async ({ page }) => {
    await mockActivity(page, { permissions: ['order:read'], role: 'staff' })
    await page.goto('/atividade')

    await expect(page).toHaveURL(/\/hoje$/)
    await expect(page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade' })).toBeHidden()
  })
})

test.describe('Minha conta with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('is reached from the menu, shows who and where, and saves the switch at once', async ({ page }) => {
    const mock = await mockActivity(page, { permissions: ['order:read'] })
    await page.goto('/hoje')
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Minha conta' }).click()

    await expect(page.getByRole('heading', { name: 'Minha conta' })).toBeVisible()
    await expect(page.getByText('ana@altarpm.com.br')).toBeVisible()
    await expect(page.getByText('Loja: Alta RPM')).toBeVisible()
    await expect(page.getByText('Papel: Dono')).toBeVisible()
    await expect(page.getByText('Vale só para esta loja.')).toBeVisible()
    const toggle = page.getByRole('switch', { name: 'Avisar quando chegar um pedido pela página da loja' })
    await expect(toggle).toBeChecked()

    await toggle.click()
    await expect(page.getByText('Aviso desligado.')).toBeVisible()
    await expect(toggle).not.toBeChecked()
    expect(mock.notices).toEqual([{ storeOrders: false, version: 1 }])

    await toggle.click()
    await expect(page.getByText('Aviso ligado.')).toBeVisible()
    expect(mock.notices.at(-1)).toEqual({ storeOrders: true, version: 2 })
  })

  test('a failed save puts the switch back and says so', async ({ page }) => {
    await mockActivity(page, { permissions: ['order:read'], noticeFails: true })
    await page.goto('/minha-conta')

    const toggle = page.getByRole('switch', { name: 'Avisar quando chegar um pedido pela página da loja' })
    await toggle.click()

    await expect(page.getByRole('alert')).toHaveText('Não foi possível salvar. Tente de novo.')
    await expect(toggle).toBeChecked()
  })

  test('a change made elsewhere is told, with "Recarregar"', async ({ page }) => {
    await mockActivity(page, { permissions: ['order:read'], noticeConflicts: true })
    await page.goto('/minha-conta')

    await page.getByRole('switch', { name: 'Avisar quando chegar um pedido pela página da loja' }).click()

    await expect(page.getByRole('alert')).toHaveText('Este aviso foi alterado em outro lugar. Recarregue para ver como está.')
    await expect(page.getByRole('button', { name: 'Recarregar' })).toBeVisible()
  })
})
