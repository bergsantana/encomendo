import { expect, type Locator, type Page, test } from '@playwright/test'

import { type Mock, mockPortal, type Options } from './portal-mock'

// "Estilo da página" and "Capa" in the Página da loja workspace at desktop size
// (ADR 0036), against `vite preview` with the API mocked (e2e/portal-mock.ts,
// written from docs/api/openapi.yaml). Run at 1440 px, where the preview is
// beside the form and "Computador" is offered. The phone is in
// phone-portal-styles.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const preview = (page: Page): Locator => page.getByRole('img', { name: 'Prévia da página da loja' })
const styles = (page: Page): Locator => page.getByRole('group', { name: 'Estilo da página' })
const saved = (page: Page): Locator => page.getByRole('status').filter({ hasText: 'Página da loja salva.' })

/** openLook opens the page on "Identidade e cores" with the mock set up as `options` says. */
async function openLook(page: Page, options: Options): Promise<Mock> {
  const mock = await mockPortal(page, options)
  await page.goto('/pagina-da-loja')
  await page.getByRole('tab', { name: 'Identidade e cores' }).click()
  await expect(styles(page)).toBeVisible()
  return mock
}

test.describe('Página da loja, styles and cover, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')
  test.use({ viewport: { width: 1440, height: 900 } })

  test('choosing Custom draws the styled page in the preview, Salvar sends the style, and a reload says Em uso', async ({ page }) => {
    const mock = await openLook(page, { motos: '' })
    await expect(styles(page).getByRole('radio', { name: 'Padrão' })).toBeChecked()

    await styles(page).getByRole('radio', { name: 'Custom' }).check()
    await expect(preview(page).locator('[data-presentation="motos_cruiser_1"]')).toBeVisible()
    // Drafted, not saved: the toolbar still names the style in use.
    await expect(page.getByText('Estilo da página: Padrão')).toBeVisible()
    expect(mock.writes).toHaveLength(0)

    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(saved(page).first()).toBeVisible()
    expect(mock.writes).toHaveLength(1)
    // The colour always goes, the style because it changed, and no hero: nothing was typed.
    expect(mock.writes[0]?.body).toEqual({ colour: 'grafite', presentationKey: 'motos_cruiser_1', version: 1 })
    await expect(page.getByText('Estilo da página: Custom')).toBeVisible()

    await page.reload()
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await expect(styles(page).getByRole('radio', { name: 'Custom' })).toBeChecked()
    await expect(styles(page).locator('label', { hasText: 'Custom' })).toContainText('Em uso')
    await expect(styles(page).locator('label', { hasText: 'Padrão' })).not.toContainText('Em uso')
    await expect(preview(page).locator('[data-presentation="motos_cruiser_1"]')).toBeVisible()
  })

  test('Clássica and then Esportiva are saved one after the other, "Em uso" following the saved one', async ({ page }) => {
    const mock = await openLook(page, { motos: 'motos_cruiser_1' })
    await expect(styles(page).locator('label', { hasText: 'Custom' })).toContainText('Em uso')

    await styles(page).getByRole('radio', { name: 'Clássica' }).check()
    await expect(preview(page).locator('[data-presentation="motos_cruiser_2"]')).toBeVisible()
    await expect(styles(page).locator('label', { hasText: 'Custom' })).toContainText('Em uso')
    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Estilo da página: Clássica')).toBeVisible()
    await expect(styles(page).locator('label', { hasText: 'Clássica' })).toContainText('Em uso')
    await expect(styles(page).locator('label', { hasText: 'Custom' })).not.toContainText('Em uso')

    await styles(page).getByRole('radio', { name: 'Esportiva' }).check()
    await expect(preview(page).locator('[data-presentation="motos_sport"]')).toBeVisible()
    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Estilo da página: Esportiva')).toBeVisible()
    expect(mock.writes.map((write) => write.body.presentationKey)).toEqual(['motos_cruiser_2', 'motos_sport'])
  })

  test('Esportiva suggests Vinho without changing the colour, and "Usar Vinho" picks it and keeps focus on the swatch', async ({ page }) => {
    await openLook(page, { motos: '' })
    const suggestion = page.getByText('Sugestão de cor para este estilo: Vinho.')
    await expect(suggestion).toBeHidden()

    await styles(page).getByRole('radio', { name: 'Esportiva' }).check()
    await expect(suggestion).toBeVisible()
    await expect(page.getByRole('radio', { name: 'Grafite' })).toBeChecked()

    await page.getByRole('button', { name: 'Usar Vinho' }).click()
    const vinho = page.getByRole('radio', { name: 'Vinho' })
    await expect(vinho).toBeChecked()
    await expect(vinho).toBeFocused()
    await expect(suggestion).toBeHidden()
    await expect(page.locator('.screen')).toHaveCSS('--enc-brand', '#7A1F34')
  })

  test('the banner "Título" shows in the preview as it is typed and is saved with the style', async ({ page }) => {
    const mock = await openLook(page, { motos: 'motos_sport' })
    await page.getByRole('tab', { name: 'Banner principal' }).click()

    await page.getByLabel('Título', { exact: true }).fill('Peças para a sua moto')
    await expect(preview(page).getByText('Peças para a sua moto').first()).toBeVisible()
    await expect(page.getByText('Alterações não salvas')).toBeVisible()
    await page.getByLabel('Título', { exact: true }).fill('Bancos sob medida')
    await expect(preview(page).getByText('Bancos sob medida').first()).toBeVisible()
    await expect(preview(page).getByText('Peças para a sua moto')).toHaveCount(0)

    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(saved(page).first()).toBeVisible()
    // The style did not change, so it is not sent; the hero did.
    expect(mock.writes[0]?.body).toEqual({ colour: 'grafite', hero: { title: 'Bancos sob medida' }, version: 1 })
  })

  test('the banner button "Leva para" offers only the destinations that are on in Catálogo', async ({ page }) => {
    await openLook(page, { motos: 'motos_cruiser_1' })
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await page.getByRole('checkbox', { name: 'Mostrar botão' }).check()
    const options = page.getByLabel('Leva para').locator('option')
    await expect(options.filter({ hasText: 'Kits prontos' })).toHaveCount(1)
    await expect(options.filter({ hasText: 'Monte o seu' })).toHaveCount(1)
    // The chosen destination is kept in the list (marked hidden) so it is never lost; pick the other to see the filter.
    await page.getByLabel('Leva para').selectOption({ label: 'Monte o seu' })

    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await page.getByRole('checkbox', { name: 'Kits prontos' }).uncheck()
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await expect(options.filter({ hasText: 'Kits prontos' })).toHaveCount(0)
    await expect(options.filter({ hasText: 'Monte o seu' })).toHaveCount(1)

    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await page.getByRole('checkbox', { name: 'Kits prontos' }).check()
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await page.getByLabel('Leva para').selectOption({ label: 'Kits prontos' })
    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await page.getByRole('checkbox', { name: 'Monte o seu' }).uncheck()
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await expect(options.filter({ hasText: 'Kits prontos' })).toHaveCount(1)
    await expect(options.filter({ hasText: 'Monte o seu' })).toHaveCount(0)
  })

  test('Computador and Celular change the preview\'s own layout, not only its size', async ({ page }) => {
    await openLook(page, { motos: 'motos_sport' })
    const devices = page.getByRole('group', { name: 'Tamanho da prévia' })
    const phone = devices.getByRole('button', { name: 'Celular' })
    const desktop = devices.getByRole('button', { name: 'Computador' })
    const orderColumn = preview(page).getByText('Seu pedido', { exact: true })
    const filterSheetButton = preview(page).getByRole('button', { name: 'Filtrar' })

    await expect(phone).toHaveAttribute('aria-pressed', 'true')
    await expect(desktop).toHaveAttribute('aria-pressed', 'false')
    await expect(filterSheetButton).toBeVisible()
    await expect(orderColumn).toBeHidden()

    await desktop.click()
    await expect(desktop).toHaveAttribute('aria-pressed', 'true')
    await expect(phone).toHaveAttribute('aria-pressed', 'false')
    await expect(orderColumn).toBeVisible()
    await expect(filterSheetButton).toBeHidden()

    await phone.click()
    await expect(filterSheetButton).toBeVisible()
    await expect(orderColumn).toBeHidden()
  })

  test('the cover framing moves with the arrows, 1 % at a time and 10 % with Shift, and Centralizar resets it', async ({ page }) => {
    const mock = await openLook(page, { motos: 'motos_cruiser_1', cover: true })
    await page.getByRole('tab', { name: 'Banner principal' }).click()
    const picker = page.getByRole('button', { name: /^Ponto principal/ })
    await expect(picker).toHaveAccessibleName('Ponto principal: 50% na horizontal, 50% na vertical')

    await picker.focus()
    for (let i = 0; i < 3; i++) await page.keyboard.press('ArrowRight')
    await page.keyboard.press('Shift+ArrowDown')
    await expect(picker).toHaveAccessibleName('Ponto principal: 53% na horizontal, 60% na vertical')
    await expect(page.getByText('Alterações não salvas')).toBeVisible()

    await page.getByRole('button', { name: 'Centralizar' }).click()
    await expect(picker).toHaveAccessibleName('Ponto principal: 50% na horizontal, 50% na vertical')

    await picker.focus()
    await page.keyboard.press('Shift+ArrowLeft')
    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(saved(page).first()).toBeVisible()
    expect(mock.writes[0]?.body).toMatchObject({ hero: { focalPoint: { x: 40, y: 50 } } })
  })

  test('a Modelo without the style says the page goes back to Padrão, and it does once confirmed', async ({ page }) => {
    const mock = await mockPortal(page, { motos: 'motos_cruiser_1' })
    await page.goto('/pagina-da-loja')
    await expect(page.getByText('Estilo da página: Custom')).toBeVisible()

    await page.getByRole('button', { name: 'Usar este modelo, Genérico' }).click()
    const dialog = page.getByRole('dialog', { name: 'Usar o modelo Genérico?' })
    await expect(dialog).toContainText('O estilo Custom é só do modelo Motos; a página volta ao Padrão.')
    await dialog.getByRole('button', { name: 'Usar modelo' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Modelo Genérico em uso.' })).toBeVisible()
    await expect(page.getByText('Estilo da página: Padrão')).toBeVisible()
    expect(mock.writes.map((write) => write.name)).toEqual(['template'])
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await expect(styles(page).getByRole('radio', { name: 'Padrão' })).toBeChecked()
    await expect(styles(page).getByRole('radio')).toHaveCount(1)
  })

  test('a save over someone else\'s change says so with Recarregar, which stays on every tab until it is used', async ({ page }) => {
    const mock = await openLook(page, { motos: '' })
    await styles(page).getByRole('radio', { name: 'Clássica' }).check()
    mock.conflict = true
    await page.getByRole('button', { name: 'Salvar' }).click()

    const line = page.getByRole('alert').filter({ hasText: 'Outra pessoa alterou esta página. Recarregue para ver a versão atual.' })
    await expect(line).toBeVisible()
    await expect(line.getByRole('button', { name: 'Recarregar' })).toBeVisible()
    expect(mock.writes).toHaveLength(0)

    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await expect(line).toBeVisible()
    await page.getByRole('tab', { name: 'Informações' }).click()
    await expect(line).toBeVisible()

    // The other person saved Custom in the meantime: Recarregar drops the draft and shows their page.
    mock.page.presentationKey = 'motos_cruiser_1'
    mock.page.version = 7
    await line.getByRole('button', { name: 'Recarregar' }).click()
    await expect(line).toBeHidden()
    await expect(page.getByText('Estilo da página: Custom')).toBeVisible()
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await expect(styles(page).getByRole('radio', { name: 'Custom' })).toBeChecked()
    await expect(page.getByText('Alterações não salvas')).toBeHidden()
  })
})
