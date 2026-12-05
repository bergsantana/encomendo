import { expect, test } from '@playwright/test'

import { mockPortal } from './portal-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Página da loja at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like portal.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/portal-mock.ts). Every tab
// must fit the width, every control a thumb hits must be 48 px tall, the
// preview is a full-screen sheet behind "Ver prévia", and its button stays on
// screen.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the menu drawer leads to it, and the form fits the screen with the preview hidden', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Página da loja', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeHidden()
    await expect(page.getByRole('group', { name: 'Tamanho da prévia' })).toBeHidden()
    await expect(page.getByText('Alta RPM').first()).toBeVisible()
    for (const name of ['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações']) await expect(page.getByRole('tab', { name })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(
      48,
      page.getByRole('link', { name: 'Abrir', exact: true }),
      page.getByRole('button', { name: 'Copiar' }),
      page.getByRole('button', { name: 'Publicar', exact: true }),
      page.getByRole('button', { name: 'Ver prévia' }),
      page.getByRole('tab', { name: 'Modelo' }),
      page.getByRole('tab', { name: 'Informações' }),
      page.getByRole('button', { name: 'Usar este modelo' }),
    )
  })

  test('the actions take two short rows of two, in reading order, so the form starts on the first screen', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    const at = async (name: string, role: 'button' | 'link' = 'button') => {
      const box = await page.getByRole(role, { name, exact: true }).boundingBox()
      if (box === null) throw new Error(`${name} is not on screen`)
      return box
    }
    const publish = await at('Publicar')
    const preview = await at('Ver prévia')
    const open = await at('Abrir', 'link')
    const copy = await at('Copiar')
    expect(copy.y, 'Abrir and Copiar share a row').toBe(open.y)
    expect(preview.y, 'Publicar and Ver prévia share a row').toBe(publish.y)
    expect(publish.y, 'the second row is under the first').toBeGreaterThan(open.y)
    expect(open.x, 'Abrir comes before Copiar').toBeLessThan(copy.x)
    expect(preview.x, 'Ver prévia comes before Publicar').toBeLessThan(publish.x)
    expect(publish.width).toBeLessThan(260)

    // The address, the live state and the style stay in view, and the first group's content starts above the bottom bar.
    await expect(page.getByText('altarpm.encomendo.com.br')).toBeVisible()
    await expect(page.getByText('Em preparação', { exact: true })).toBeVisible()
    await expect(page.getByText('Estilo da página: Padrão')).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Modelo' })).toBeInViewport({ ratio: 1 })
    await expect(page.getByRole('heading', { name: 'Genérico' })).toBeInViewport({ ratio: 1 })
    await expectNoSideScroll(page)
  })

  test('the open group is marked by a yellow underline, and its sheet says what Modelo changes', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    const open = page.getByRole('tab', { name: 'Modelo' })
    await expect(open).toHaveAttribute('aria-selected', 'true')
    // Safety Yellow (#ffc800) as an inset line, so the state is not colour alone: the open tab is also bold.
    expect(await open.evaluate((node) => getComputedStyle(node).boxShadow)).toContain('rgb(255, 200, 0)')
    expect(await open.evaluate((node) => Number(getComputedStyle(node).fontWeight))).toBeGreaterThanOrEqual(600)
    await expect(page.getByRole('tabpanel').getByRole('heading', { name: 'Modelo do negócio' })).toBeVisible()
    await expect(page.getByRole('tabpanel')).toContainText('O modelo muda as palavras da loja')

    await page.getByRole('tab', { name: 'Informações' }).click()
    await expect(page.getByRole('tab', { name: 'Informações' })).toBeInViewport({ ratio: 1 })
    await expect(page.getByRole('tabpanel').getByRole('heading', { name: 'Informações', exact: true })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('once live, "Tirar do ar" joins the rows and every action stays 48 px', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')
    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByText('No ar', { exact: true })).toBeVisible()

    await expectThumbSized(48, page.getByRole('button', { name: 'Ver prévia' }), page.getByRole('link', { name: 'Abrir', exact: true }), page.getByRole('button', { name: 'Copiar' }), page.getByRole('button', { name: 'Tirar do ar', exact: true }))
    await expect(page.getByRole('tab', { name: 'Modelo' })).toBeInViewport({ ratio: 1 })
    await expectNoSideScroll(page)
  })

  test('every tab fits the width and its controls are 48 px', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await expect(page.getByLabel('Azul')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Azul'), page.getByLabel('Enviar logo'), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await expect(page.getByRole('checkbox', { name: 'Kits prontos' })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('checkbox', { name: 'Kits prontos' }), page.getByRole('checkbox', { name: 'Monte o seu' }), page.getByRole('checkbox', { name: 'Acompanhar pedido' }), page.getByLabel('Filtro da página'), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Informações' }).click()
    await page.getByRole('button', { name: 'Adicionar informação' }).click()
    await expect(page.getByLabel('Descrição curta')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Descrição curta'), page.getByLabel('Horário'), page.getByLabel('Endereço para retirada'), page.getByLabel('Título'), page.getByRole('button', { name: 'Adicionar informação' }), page.getByRole('link', { name: 'Alterar em Configurações' }))

    await expect(page.getByRole('tab', { name: 'Pagamento' })).toHaveCount(0)
  })

  test('the appearance groups fit 390 px with thumb-sized controls and one Salvar each', async ({ page }) => {
    await mockPortal(page, { motos: 'motos_cruiser_1', cover: true })
    await page.goto('/pagina-da-loja')

    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await page.getByRole('radio', { name: /^Garagem/ }).check()
    await page.getByText('Personalizar cores').click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('radio', { name: 'Automática' }), page.locator('details input[type=text]').first(), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Cabeçalho' }).click()
    await page.getByRole('button', { name: 'Adicionar link' }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Texto do link'), page.getByRole('button', { name: 'Adicionar link' }), page.getByRole('button', { name: 'Remover link 1' }), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Banner principal' }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Título', { exact: true }), page.getByRole('checkbox', { name: 'Mostrar botão' }), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Faixa' }).click()
    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Texto', { exact: true }), page.getByLabel('Ícone'), page.getByLabel('Tipo'), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Catálogo' }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('checkbox', { name: 'Mostrar preço à vista / Pix' }), page.getByRole('button', { name: 'Salvar' }))

    await page.getByRole('tab', { name: 'Rodapé' }).click()
    await page.getByRole('button', { name: 'Adicionar rede' }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('checkbox', { name: 'Mostrar o rodapé' }), page.getByLabel('E-mail'), page.getByRole('button', { name: 'Adicionar rede' }), page.getByRole('button', { name: 'Salvar' }))
  })

  test('"Ver prévia" opens the page as a full-screen sheet, with Fechar on screen', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Ver prévia' }).click()
    const sheet = await expectSheetFits(page, 'Prévia da página', ['Fechar'])
    await expect(sheet.getByText('Kits prontos')).toBeVisible()
    await expect(sheet.getByText('Monte o seu')).toBeVisible()
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Fechar' }))

    await sheet.getByRole('button', { name: 'Fechar' }).click()
    await expect(sheet).toBeHidden()
  })

  test('"Ver prévia" draws the drafted style with the catalog, inside the sheet', async ({ page }) => {
    await mockPortal(page, { motos: '' })
    await page.goto('/pagina-da-loja')
    await page.getByRole('tab', { name: 'Identidade e cores' }).click()
    await page.getByLabel('Custom').check()

    await page.getByRole('button', { name: 'Ver prévia' }).click()
    const sheet = await expectSheetFits(page, 'Prévia da página', ['Fechar'])
    await expect(sheet.locator('[data-presentation="motos_cruiser_1"]')).toBeVisible()
    await expect(sheet.getByText('Guidão baixo com um nome bem comprido de proposito')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the confirmations are full-screen sheets with both buttons on screen', async ({ page }) => {
    const mock = await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    const sheet = await expectSheetFits(page, 'Publicar a página da loja?', ['Publicar', 'Voltar'])
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Publicar', exact: true }), sheet.getByRole('button', { name: 'Voltar' }))
    await sheet.getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página publicada.' })).toBeVisible()
    expect(mock.writes.map((write) => write.name)).toEqual(['publish'])

    await page.getByRole('button', { name: 'Tirar do ar', exact: true }).click()
    await expectSheetFits(page, 'Tirar a página do ar?', ['Tirar do ar', 'Voltar'])
    await page.getByRole('dialog').getByRole('button', { name: 'Voltar' }).click()
    await expectNoSideScroll(page)
  })

  test('a live page that takes no orders says so on a phone, with the link and the confirmation fitting', async ({ page }) => {
    await mockPortal(page, { published: true })
    await page.goto('/pagina-da-loja')

    await expect(page.getByText('A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Ir para Pagamento' })).toBeVisible()
    await expectThumbSized(48, page.getByRole('link', { name: 'Ir para Pagamento' }))
    await expectNoSideScroll(page)
  })

  test('the Publicar confirmation is a sheet that fits and says the page takes no orders yet', async ({ page }) => {
    await mockPortal(page)
    await page.goto('/pagina-da-loja')

    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    const sheet = await expectSheetFits(page, 'Publicar a página da loja?', ['Publicar', 'Voltar'])
    await expect(sheet).toContainText('A página ainda não recebe pedidos: falta a conta do Asaas aprovada.')
  })
})
