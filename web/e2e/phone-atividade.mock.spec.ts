import { expect, test } from '@playwright/test'

import { fixClock, mockActivity } from './atividade-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Atividade and Minha conta at phone size (ADR 0029), in the `phone` project
// of playwright.config.ts: 390 x 844, touch. Like atividade.mock.spec.ts it
// runs against `vite preview` with the API mocked (e2e/atividade-mock.ts).
// Nothing may scroll sideways, every control a thumb hits is 48 px tall, and
// the filters live in a full-screen sheet.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Atividade and Minha conta at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test.beforeEach(async ({ page }) => {
    await fixClock(page)
  })

  test('the drawer leads to Atividade, whose entries are cards that fit the screen', async ({ page }) => {
    await mockActivity(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expect(page.getByText('Ana Souza alterou o pedido P-0231')).toBeVisible()
    // The filters are behind "Filtrar", not on the page.
    await expect(page.getByLabel('Área')).toBeHidden()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Filtrar', exact: true }), page.getByRole('button', { name: 'Ver alterações' }).first())
  })

  test('a long name and the open changes do not push the page sideways', async ({ page }) => {
    await mockActivity(page)
    await page.goto('/atividade')
    await expect(page.getByText('Ana Souza alterou as configurações')).toBeVisible()

    for (const button of await page.getByRole('button', { name: 'Ver alterações' }).all()) await button.click()

    await expect(page.getByText('Dias de Montagem: 3 → 5')).toBeVisible()
    await expect(page.getByText('Pagamento de R$ 300,00 (Pix): Anulado: Não → Sim')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('"Filtrar" opens the full-screen "Filtros" sheet, and "Ver resultados" applies it', async ({ page }) => {
    const mock = await mockActivity(page)
    await page.goto('/atividade')
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()

    await page.getByRole('button', { name: 'Filtrar', exact: true }).click()
    const sheet = await expectSheetFits(page, 'Filtros', ['Ver resultados', 'Fechar'])
    await expectThumbSized(48, sheet.getByLabel('Área'), sheet.getByLabel('Pessoa'), sheet.getByLabel('De'), sheet.getByLabel('Até'), sheet.getByRole('button', { name: 'Limpar filtros' }), sheet.getByRole('button', { name: 'Ver resultados' }), sheet.getByRole('button', { name: 'Fechar' }))

    await sheet.getByLabel('Área').selectOption({ label: 'Pedidos' })
    await sheet.getByRole('button', { name: 'Ver resultados' }).click()

    await expect(sheet).toBeHidden()
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeHidden()
    await expect(page.getByRole('button', { name: 'Filtrar (1)' })).toBeVisible()
    expect(mock.audit.at(-1)?.get('area')).toBe('pedidos')
    await expectNoSideScroll(page)
  })

  test('"Fechar" leaves the sheet without applying it', async ({ page }) => {
    const mock = await mockActivity(page)
    await page.goto('/atividade')
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()

    await page.getByRole('button', { name: 'Filtrar', exact: true }).click()
    const sheet = await expectSheetFits(page, 'Filtros', ['Ver resultados', 'Fechar'])
    await sheet.getByLabel('Área').selectOption({ label: 'Pedidos' })
    await sheet.getByRole('button', { name: 'Fechar' }).click()

    await expect(sheet).toBeHidden()
    await expect(page.getByText('Ana Souza criou o item Guidão baixo')).toBeVisible()
    expect(mock.audit).toHaveLength(1)
  })

  test('Minha conta fits the screen, with a switch a thumb can hit', async ({ page }) => {
    await mockActivity(page, { permissions: ['order:read'] })
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Minha conta', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Minha conta' })).toBeVisible()
    await expect(page.getByText('Loja: Alta RPM')).toBeVisible()
    const toggle = page.getByRole('switch', { name: 'Avisar quando chegar um pedido pela página da loja' })
    await expectNoSideScroll(page)
    await expectThumbSized(48, toggle)

    await toggle.click()
    await expect(page.getByText('Aviso desligado.')).toBeVisible()
    await expectNoSideScroll(page)
  })
})
