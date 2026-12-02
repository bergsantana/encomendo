import { test } from '@playwright/test'

import { mockPortal } from './portal-mock'
import { brokenFileChangesNothing, buttonsFitAPhone, exportedFileComesBack, importPreviewsAndSaves } from './portal-style-file'

// "Importar estilo" and "Exportar estilo" at phone size (ADR 0029, 390 x 844),
// in the `phone` project, against `vite preview` with the API mocked. The
// preview is a sheet behind "Ver prévia"; the dialog is a full-screen sheet.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja, style file, at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the buttons and the dialog are thumb sized and fit the screen', async ({ page }) => {
    await mockPortal(page, { motos: 'motos_cruiser_2' })
    await buttonsFitAPhone(page)
  })

  test('the IRON GARAGE file fills the preview, saves nothing, and Salvar sends its values', async ({ page }) => {
    const mock = await mockPortal(page, { motos: 'motos_cruiser_2' })
    await importPreviewsAndSaves(page, mock, true)
  })

  test('a broken file shows why and changes nothing', async ({ page }) => {
    const mock = await mockPortal(page, { motos: 'motos_cruiser_2' })
    await brokenFileChangesNothing(page, mock, true)
  })

  test('the downloaded file is the format Importar reads', async ({ page }) => {
    await mockPortal(page, { motos: 'motos_cruiser_2' })
    await exportedFileComesBack(page)
  })
})
