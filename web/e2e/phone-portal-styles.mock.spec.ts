import { expect, type Page, test } from '@playwright/test'

import { mockPortal, type Options } from './portal-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// "Estilo da página" and "Capa" at phone size (ADR 0029, 390 x 844), in the
// `phone` project, against `vite preview` with the API mocked. One group is
// open at a time and the preview is a full-screen sheet behind "Ver prévia".
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

async function openLook(page: Page, options: Options): Promise<void> {
  await mockPortal(page, options)
  await page.goto('/pagina-da-loja')
  await page.getByRole('tab', { name: 'Identidade e cores' }).click()
  await expect(page.getByRole('group', { name: 'Estilo da página' })).toBeVisible()
}

test.describe('Página da loja, styles and cover, at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('one group at a time, with no device choice and no side scroll', async ({ page }) => {
    await openLook(page, { motos: 'motos_sport', cover: true })

    await expect(page.getByRole('group', { name: 'Tamanho da prévia' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Computador' })).toHaveCount(0)
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeHidden()
    await expect(page.getByRole('tabpanel')).toHaveCount(1)
    await expect(page.getByRole('group', { name: 'Estilo da página' })).toBeVisible()
    await expect(page.getByRole('group', { name: 'Cor da loja' })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the style cards, the colour suggestion and the framing are thumb sized', async ({ page }) => {
    await openLook(page, { motos: '', cover: true })
    const styles = page.getByRole('group', { name: 'Estilo da página' })

    await styles.getByRole('radio', { name: 'Esportiva' }).check()
    await expect(page.getByText('Sugestão de cor para este estilo: Vinho.')).toBeVisible()
    await expectThumbSized(48, styles.getByRole('radio', { name: 'Padrão' }), styles.getByRole('radio', { name: 'Custom' }), styles.getByRole('radio', { name: 'Clássica' }), styles.getByRole('radio', { name: 'Esportiva' }))
    await expectThumbSized(48, page.getByRole('button', { name: 'Usar Vinho' }), page.getByRole('button', { name: 'Salvar' }))
    await expectNoSideScroll(page)

    await page.getByRole('button', { name: 'Usar Vinho' }).click()
    await expect(page.getByRole('radio', { name: 'Vinho' })).toBeFocused()
    await expectNoSideScroll(page)

    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await expectThumbSized(48, page.getByLabel('Título', { exact: true }), page.getByLabel('Texto', { exact: true }), page.getByRole('checkbox', { name: 'Mostrar botão' }), page.getByRole('button', { name: 'Centralizar' }), page.getByRole('button', { name: 'Salvar' }))
    await expectNoSideScroll(page)
  })

  test('"Ver prévia" shows the typed cover title, and Fechar keeps the form and gives focus back to the button', async ({ page }) => {
    await openLook(page, { motos: 'motos_cruiser_1' })
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await page.getByLabel('Título', { exact: true }).fill('Peças para a sua moto')
    const open = page.getByRole('button', { name: 'Ver prévia' })

    await open.click()
    const sheet = await expectSheetFits(page, 'Prévia da página', ['Fechar'])
    await expect(sheet.locator('[data-presentation="motos_cruiser_1"]')).toBeVisible()
    await expect(sheet.getByText('Peças para a sua moto').first()).toBeVisible()
    await sheet.getByRole('button', { name: 'Fechar' }).click()

    await expect(sheet).toBeHidden()
    await expect(page.getByRole('tab', { name: 'Banner principal' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByLabel('Título', { exact: true })).toHaveValue('Peças para a sua moto')
    await expect(page.getByText('Alterações não salvas')).toBeVisible()
    await expect(open).toBeFocused()
    await expectNoSideScroll(page)
  })
})
