import { expect, test } from '@playwright/test'

import { mockPortal } from './portal-mock'

// Página da loja at desktop size, against `vite preview` with the API mocked
// (e2e/portal-mock.ts, written from docs/api/openapi.yaml), so this spec runs
// in CI with no stack. The phone sizes are in phone-portal.mock.spec.ts; the
// real stack is covered by the milestone 7 close.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the owner finds it in the menu and sees the tabs, the address and the preview beside the form', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    const menu = page.getByRole('navigation', { name: 'Menu principal' })
    await expect(menu.getByRole('link', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByText('altarpm.encomendo.com.br')).toBeVisible()
    await expect(page.getByText('Em preparação', { exact: true })).toBeVisible()
    for (const name of ['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações']) await expect(page.getByRole('tab', { name })).toBeVisible()

    // At desktop width the preview sits to the right of the form, at phone width, and there is no "Ver prévia" button.
    const preview = page.getByRole('img', { name: 'Prévia da página da loja' })
    await expect(preview.getByText('Kits prontos')).toBeVisible()
    await expect(page.getByText('Prévia: mostra só o que está marcado No portal.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Ver prévia' })).toBeHidden()
    const form = await page.getByRole('tabpanel').boundingBox()
    const frame = await preview.boundingBox()
    expect(frame?.x ?? 0).toBeGreaterThan((form?.x ?? 0) + (form?.width ?? 0) - 1)
    expect(frame?.width).toBeGreaterThanOrEqual(390)

    // The toolbar: the style in use. At 1280 px there is no room for a desktop page beside the form: no device group.
    await expect(page.getByText('Estilo da página: Padrão')).toBeVisible()
    await expect(page.getByRole('group', { name: 'Tamanho da prévia' })).toBeHidden()
    await expect(page.getByRole('button', { name: 'Ver prévia' })).toBeHidden()

    await expect(page.getByRole('link', { name: 'Abrir' })).toHaveAttribute('target', '_blank')
    await expect(page.getByRole('link', { name: 'Abrir' })).toHaveAttribute('rel', 'noopener')
  })

  test('from 1360 px "Computador" and "Celular" change the preview, Celular first', async ({ page }) => {
    await mockPortal(page)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/pagina-da-loja')

    const devices = page.getByRole('group', { name: 'Tamanho da prévia' })
    await expect(devices.getByRole('button', { name: 'Celular' })).toHaveAttribute('aria-pressed', 'true')
    await devices.getByRole('button', { name: 'Computador' }).click()
    await expect(devices.getByRole('button', { name: 'Computador' })).toHaveAttribute('aria-pressed', 'true')
    await expect(page.getByRole('button', { name: 'Ver prévia' })).toBeHidden()

    // The window shrinks below 1360 px: the choice is hidden and the preview is a phone; it comes back with the width.
    await page.setViewportSize({ width: 1300, height: 900 })
    await expect(devices).toBeHidden()
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeVisible()
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(devices.getByRole('button', { name: 'Computador' })).toHaveAttribute('aria-pressed', 'true')
  })

  test('at 1440 px the group rail, the preview sheet and the open group\'s sheet stand side by side, with the device choice in the preview\'s sheet', async ({ page }) => {
    await mockPortal(page)
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.goto('/pagina-da-loja')

    const rail = await page.getByRole('tablist', { name: 'Seções da página da loja' }).boundingBox()
    const previewSheet = page.locator('aside').filter({ has: page.getByRole('heading', { name: 'Prévia da loja' }) })
    const preview = await previewSheet.boundingBox()
    const groupSheet = await page.getByRole('tabpanel').boundingBox()
    expect(rail && preview && groupSheet).toBeTruthy()
    expect(preview?.x ?? 0).toBeGreaterThan((rail?.x ?? 0) + (rail?.width ?? 0) - 1)
    expect(groupSheet?.x ?? 0).toBeGreaterThan((preview?.x ?? 0) + (preview?.width ?? 0) - 1)
    expect(Math.abs((preview?.y ?? 0) - (groupSheet?.y ?? 0)), 'the two sheets start at the same height').toBeLessThan(2)

    // The device choice and the explanation are in the preview's sheet, over the frame; the page head has neither.
    await expect(previewSheet.getByRole('group', { name: 'Tamanho da prévia' })).toBeVisible()
    await expect(previewSheet.getByText('Clique em uma parte da prévia para editá-la.')).toBeVisible()
    await expect(page.locator('.enc-page-header').getByRole('group', { name: 'Tamanho da prévia' })).toHaveCount(0)

    // "Modelo" says it changes the words, and that the look is the style.
    await expect(page.getByRole('tabpanel').getByRole('heading', { name: 'Modelo do negócio' })).toBeVisible()
    await expect(page.getByRole('tabpanel')).toContainText('O modelo muda as palavras da loja')
    await expect(page.getByRole('tabpanel')).toContainText('A aparência da página é o estilo, em Identidade e cores.')
  })

  test('the style file is with the appearance controls, and the page head keeps the address and publication', async ({ page }) => {
    await mockPortal(page)
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.goto('/pagina-da-loja')

    const head = page.locator('.enc-page-header')
    for (const name of ['Abrir', 'Copiar', 'Publicar']) await expect(head.getByRole(name === 'Abrir' ? 'link' : 'button', { name, exact: true })).toBeVisible()
    await expect(head.getByRole('button', { name: /estilo/ })).toHaveCount(0)
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    const appearance = page.getByRole('tabpanel')
    await expect(appearance.getByRole('button', { name: 'Importar estilo', exact: true })).toBeVisible()
    await expect(appearance.getByRole('button', { name: 'Exportar estilo', exact: true })).toBeVisible()
  })

  for (const width of [901, 1000, 1100, 1359]) {
    test(`at ${width} px the eight groups are one row that scrolls on its own, with the preview beside the form`, async ({ page }) => {
      await mockPortal(page)
      await page.setViewportSize({ width, height: 900 })
      await page.goto('/pagina-da-loja')

      const tabs = page.getByRole('tablist', { name: 'Seções da página da loja' })
      await expect(page.getByRole('tab', { name: 'Informações' })).toBeVisible()
      // The row may be wider than its box (it scrolls), but never widens the page.
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
      const boxes = await Promise.all(['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações'].map((name) => page.getByRole('tab', { name }).boundingBox()))
      expect(new Set(boxes.map((box) => box?.y)).size, 'one row').toBe(1)
      // The open group is always brought into view, whatever its place in the row.
      await page.getByRole('tab', { name: 'Informações' }).click()
      await expect(page.getByRole('tab', { name: 'Informações' })).toBeInViewport({ ratio: 1 })
      expect(await tabs.evaluate((node) => node.scrollWidth >= node.clientWidth)).toBe(true)
      await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeVisible()
    })
  }

  test('below 900 px the preview moves behind "Ver prévia", as on the phone', async ({ page }) => {
    await mockPortal(page)
    await page.setViewportSize({ width: 800, height: 900 })
    await page.goto('/pagina-da-loja')

    await expect(page.getByRole('heading', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeHidden()
    await expect(page.getByRole('group', { name: 'Tamanho da prévia' })).toBeHidden()
    await page.getByRole('button', { name: 'Ver prévia' }).click()
    const sheet = page.getByRole('dialog', { name: 'Prévia da página' })
    await expect(sheet.getByText('Kits prontos')).toBeVisible()
    await sheet.getByRole('button', { name: 'Fechar' }).click()
    await expect(sheet).toBeHidden()
  })

  test('Modelo asks first, then puts the words of the template everywhere', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await expect(page.getByText('Em uso')).toBeVisible()
    await page.getByRole('button', { name: 'Usar este modelo' }).click()
    const dialog = page.getByRole('dialog', { name: 'Usar o modelo Motos?' })
    await expect(dialog).toContainText('As palavras da loja passam a ser Peças, Moto e Instalação.')
    await dialog.getByRole('button', { name: 'Voltar' }).click()
    expect(mock.writes).toHaveLength(0)

    await page.getByRole('button', { name: 'Usar este modelo' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Usar modelo' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Modelo Motos em uso.' })).toBeVisible()
    expect(mock.writes.map((write) => write.name)).toEqual(['template'])
  })

  test('Identidade e cores paints the preview with the swatch before saving, then saves it', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()

    // The ten swatches; "Estilo da página" has radios of its own.
    await expect(page.getByRole('group', { name: 'Cor da loja' }).getByRole('radio')).toHaveCount(10)
    await page.getByLabel('Vinho').check()
    await expect(page.locator('.screen')).toHaveCSS('--enc-brand', '#7A1F34')
    expect(mock.writes).toHaveLength(0)

    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página da loja salva.' })).toBeVisible()
    expect(mock.writes[0]).toMatchObject({ name: 'look', body: { colour: 'vinho', version: 1 } })
  })

  test('a click on a part of the preview opens its group, and hovering names it', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')
    const header = page.getByRole('img', { name: 'Prévia da página da loja' }).locator('[data-edit-group=cabecalho]')

    // The picture is inert, so the mouse goes to the point, as a person's would.
    const box = await header.boundingBox()
    if (box === null) throw new Error('the preview header is not on screen')
    await page.mouse.move(box.x + 8, box.y + box.height / 2)
    await expect(page.getByText('Editar: Cabeçalho')).toBeVisible()
    await page.mouse.click(box.x + 8, box.y + box.height / 2)

    await expect(page.getByRole('tab', { name: 'Cabeçalho' })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('tab', { name: 'Cabeçalho' })).toBeFocused()
  })

  test('Informações show in the preview as they are typed', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')
    await page.getByRole('tab', { name: 'Informações' }).click()

    await page.getByLabel('Descrição curta').fill('Bancos e guidões feitos sob medida')
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' }).getByText('Bancos e guidões feitos sob medida')).toBeVisible()
    await page.getByLabel('Horário').fill('x'.repeat(121))
    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Use até 120 caracteres.')).toBeVisible()
    await expect(page.getByText('(92) 99123-4567')).toBeVisible()
  })

  test('there is no Pagamento tab and no PIX key: the page is paid only through Asaas', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await expect(page.getByRole('tab', { name: 'Pagamento' })).toHaveCount(0)
    for (const tab of await page.getByRole('tab').all()) await tab.click()
    await expect(page.getByLabel('Chave', { exact: true })).toHaveCount(0)
    await expect(page.getByText('Chave PIX')).toHaveCount(0)
    expect(mock.writes).toEqual([])
  })

  test('a live page with no approved account says it takes no orders yet, and the Dono can go to Pagamento', async ({ page }) => {
    await mockPortal(page, { published: true })
    await page.goto('/pagina-da-loja')

    await expect(page.getByText('A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Ir para Pagamento' })).toHaveAttribute('href', '/configuracoes#pagamento')
  })

  test('the Admin reads the same line without the link', async ({ page }) => {
    await mockPortal(page, { published: true, role: 'admin' })
    await page.goto('/pagina-da-loja')

    await expect(page.getByText('A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Ir para Pagamento' })).toHaveCount(0)
  })

  test('a live page whose account is approved says nothing of the sort', async ({ page }) => {
    await mockPortal(page, { published: true, approved: true })
    await page.goto('/pagina-da-loja')

    await expect(page.getByText('No ar', { exact: true })).toBeVisible()
    await expect(page.getByText('ainda não recebe pedidos')).toHaveCount(0)
  })

  test('Publicar is allowed without an account, and its confirmation adds that the page takes no orders yet', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Publicar a página da loja?' })
    await expect(dialog).toContainText('A página ainda não recebe pedidos: falta a conta do Asaas aprovada.')
    await dialog.getByRole('button', { name: 'Publicar', exact: true }).click()

    await expect(page.getByText('A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada.')).toBeVisible()
    expect(mock.writes.map((write) => write.name)).toEqual(['publish'])
  })

  test('Publicar asks first, then the page is No ar and can be taken down', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Publicar a página da loja?' })
    await expect(dialog).toContainText('Ela fica aberta para qualquer pessoa em altarpm.encomendo.com.br.')
    await dialog.getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página publicada.' })).toBeVisible()
    await expect(page.getByText('No ar', { exact: true })).toBeVisible()

    await page.getByRole('button', { name: 'Tirar do ar', exact: true }).click()
    const down = page.getByRole('dialog', { name: 'Tirar a página do ar?' })
    await expect(down).toContainText('Os links de pedidos continuam funcionando.')
    await down.getByRole('button', { name: 'Tirar do ar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página fora do ar.' })).toBeVisible()
    expect(mock.writes.map((write) => write.name)).toEqual(['publish', 'unpublish'])
  })

  test('Publicar with nothing marked No portal says so and leads to Catálogo', async ({ page }) => {
    await mockPortal(page, { nothingPublished: true })
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Publicar', exact: true }).click()

    await expect(page.getByRole('alert')).toContainText('Marque ao menos um item ou kit No portal antes de publicar.')
    await page.getByRole('link', { name: 'Ir para Catálogo' }).click()
    await expect(page).toHaveURL(/\/catalogo$/)
  })
})
