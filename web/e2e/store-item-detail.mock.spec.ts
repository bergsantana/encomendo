import { expect, test, type Page } from '@playwright/test'

import { mockStore } from './store-mock'
import { expectNoOverflow, openStyled, styles } from './store-styles-support'
import { expectSheetFits } from './support'

// The item detail of "Monte o seu": the name or photo of an item card opens its photos, description, price and
// "Adicionar" in a dialog (a full-height sheet on a phone), on Padrão and on every style, with the API mocked
// (e2e/store-mock.ts), in the `store` and `store-phone` projects. The real server sends the same fields.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const mirror = 'Espelho retrovisor'
/** noite is the "Noite" combination of "Cores da loja" (appearance/theme.ts), a dark page. */
const noite = {
  ground: '#12161C', section: '#1A2029', surface: '#222A35', text: '#EEF2F6', muted: '#A9B4C2',
  accent: '#3FB68B', button: '#3FB68B', buttonText: '#0B1210', link: '#7CD3B0',
  header: '#0B0E13', headerText: '#EEF2F6', footer: '#0B0E13', footerText: '#C9D2DC',
}

const opener = (page: Page, name = mirror) => page.getByRole('button', { name, exact: true })
const isPhone = (page: Page) => (page.viewportSize()?.width ?? 0) <= 640

/** expectDialogShape checks the dialog is a full-height sheet on a phone, and a centred dialog of at most 720 px on a desktop. */
async function expectDialogShape(page: Page, name: string): Promise<void> {
  if (isPhone(page)) {
    await expectSheetFits(page, name, ['Fechar'])
    return
  }
  const dialog = page.getByRole('dialog', { name, exact: true })
  await expect(dialog).toBeVisible()
  const box = await dialog.boundingBox()
  const width = page.viewportSize()?.width ?? 0
  expect(box?.width ?? 0).toBeLessThanOrEqual(720)
  expect(Math.abs((box?.x ?? 0) + (box?.width ?? 0) / 2 - width / 2), 'the dialog is centred').toBeLessThanOrEqual(2)
}

/** exerciseDetail opens the mirror's detail from its name, reads it, adds from it and closes it, with focus coming back. */
async function exerciseDetail(page: Page): Promise<void> {
  const trigger = opener(page)
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: mirror, exact: true })
  await expectDialogShape(page, mirror)

  await expect(dialog.getByRole('heading', { name: mirror })).toBeVisible()
  await expect(dialog.getByText('Par de espelhos retrovisores.')).toBeVisible()
  await expect(dialog.getByText('Acabamento preto fosco, com haste curta.')).toBeVisible()
  await expect(dialog).toContainText('R$ 80,00')
  await expect(dialog).toContainText('Pronto em até 4 dias')
  await expect(dialog).not.toContainText('R$ 0,00')
  await expect(dialog.locator('.item-detail__description')).toHaveCSS('white-space', 'pre-line')
  await expectNoOverflow(page)

  // Both photos: the second thumbnail swaps the main picture, whose alt is the item's name.
  const main = dialog.locator('figure > img')
  await expect(main).toHaveAttribute('alt', mirror)
  await expect(dialog.getByRole('button', { name: /^Ver foto/ })).toHaveCount(2)
  await dialog.getByRole('button', { name: 'Ver foto 2 de 2' }).click()
  await expect(main).toHaveAttribute('src', /-2$/)
  await expect.poll(() => main.evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0)).toBe(true)

  await dialog.getByRole('button', { name: `Adicionar ${mirror}` }).click()
  await expect(dialog.getByRole('group', { name: `Quantidade de ${mirror}` })).toContainText('1')
  await dialog.getByRole('button', { name: `Aumentar ${mirror}` }).click()
  await expect(dialog.getByRole('group', { name: `Quantidade de ${mirror}` })).toContainText('2')

  await dialog.getByRole('button', { name: 'Fechar', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  // The card behind it shows the same quantity.
  await expect(page.getByRole('group', { name: `Quantidade de ${mirror}` })).toContainText('2')
  await expectNoOverflow(page)

  await trigger.press('Enter')
  await expect(dialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
}

test.describe('the item detail, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Padrão: opens from the name in Monte o seu, shows the item and adds from it', async ({ page }) => {
    await mockStore(page, { photos: true })
    await page.goto('/')
    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await expect(page.getByRole('heading', { name: 'Monte o seu' })).toBeVisible()

    await exerciseDetail(page)
  })

  test('Padrão: the photo opens it too, and Tab stays inside the dialog', async ({ page }) => {
    await mockStore(page, { photos: true })
    await page.goto('/monte')

    // A real click lands on the card's own layer over the photo, so click where the photo is, not on the <img> itself.
    const photo = await page.locator('article', { has: opener(page) }).locator('img').boundingBox()
    if (photo === null) throw new Error('the card has no photo')
    await page.mouse.click(photo.x + photo.width / 2, photo.y + photo.height / 2)
    const dialog = page.getByRole('dialog', { name: mirror, exact: true })
    await expect(dialog).toBeVisible()

    for (let press = 0; press < 12; press += 1) {
      await page.keyboard.press('Tab')
      expect(await dialog.evaluate((element) => element.contains(document.activeElement)), `focus left the dialog after ${press + 1} Tab`).toBe(true)
    }
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
  })

  test('Padrão: an item with options opens the options sheet above the detail', async ({ page }) => {
    await mockStore(page, { photos: true })
    await page.goto('/monte')

    await opener(page, 'Capa de banco').click()
    const detail = page.getByRole('dialog', { name: 'Capa de banco', exact: true })
    await expect(detail).toContainText('Você escolhe: Cor da capa.')
    await detail.getByRole('button', { name: 'Adicionar Capa de banco' }).click()

    // Two dialogs: the options sheet is the last one and is the one in front.
    await expect(page.getByRole('dialog')).toHaveCount(2)
    const options = page.getByRole('dialog').last()
    await options.getByLabel(/Vermelha/).check()
    await options.getByRole('button', { name: 'Adicionar', exact: true }).click()

    await expect(page.getByRole('dialog')).toHaveCount(1)
    await expect(detail.getByRole('group', { name: 'Quantidade de Capa de banco' })).toContainText('1')
    await detail.getByRole('button', { name: 'Fechar', exact: true }).click()
    await expect(opener(page, 'Capa de banco')).toBeFocused()
  })

  test('shows "Preço sob consulta" and "Consultar produto" for an item on request, and nothing to add', async ({ page }) => {
    await mockStore(page, { photos: true, onRequest: true })
    await page.goto('/monte')

    await opener(page, 'Escapamento sob medida').click()
    const dialog = page.getByRole('dialog', { name: 'Escapamento sob medida', exact: true })
    await expectDialogShape(page, 'Escapamento sob medida')

    await expect(dialog).toContainText('Preço sob consulta')
    await expect(dialog).toContainText('Feito para a sua moto, depois de uma conversa com a loja.')
    await expect(dialog).not.toContainText('R$')
    await expect(dialog.getByRole('link', { name: /Consultar produto/ })).toHaveAttribute('href', /^https:\/\/wa\.me\//)
    await expect(dialog.getByRole('button', { name: /^Adicionar/ })).toHaveCount(0)
    await expectNoOverflow(page)
  })

  test('on the dark theme the dialog keeps the page\'s colours, and stays readable', async ({ page }) => {
    await mockStore(page, { photos: true, theme: { preset: 'noite', colours: noite } })
    await page.goto('/monte')

    await opener(page).click()
    const dialog = page.getByRole('dialog', { name: mirror, exact: true })
    await expect(dialog).toBeVisible()
    // Surface #222A35 with text #EEF2F6: the dialog takes the page's roles, not a fixed white and graphite.
    await expect(dialog).toHaveCSS('background-color', 'rgb(34, 42, 53)')
    await expect(dialog.locator('.item-detail__description')).toHaveCSS('color', 'rgb(238, 242, 246)')
    await expect(dialog.getByRole('heading', { name: mirror })).toHaveCSS('color', 'rgb(238, 242, 246)')
  })

  for (const style of styles) {
    test(`${style.name}: opens the detail from the catalog and closes it`, async ({ page }) => {
      await openStyled(page, style)

      await exerciseDetail(page)
    })
  }
})
