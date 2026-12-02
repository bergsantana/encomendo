import { test } from '@playwright/test'

import { mockPortal } from './portal-mock'
import { brokenFileChangesNothing, exportedFileComesBack, importPreviewsAndSaves } from './portal-style-file'

// "Importar estilo" and "Exportar estilo" at desktop size (ADR 0037 section
// 10), against `vite preview` with the API mocked (e2e/portal-mock.ts). The
// example file is docs/examples/store-style/iron-garage.json. The phone
// sizes are in phone-portal-style-file.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja, style file, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the IRON GARAGE file fills the preview at once, saves nothing, and Salvar sends its values', async ({ page }) => {
    const mock = await mockPortal(page, { motos: 'motos_cruiser_2' })
    await importPreviewsAndSaves(page, mock, false)
  })

  test('a broken file shows why and changes nothing', async ({ page }) => {
    const mock = await mockPortal(page, { motos: 'motos_cruiser_2' })
    await brokenFileChangesNothing(page, mock, false)
  })

  test('the downloaded file is the format Importar reads', async ({ page }) => {
    await mockPortal(page, { motos: 'motos_cruiser_2' })
    await exportedFileComesBack(page)
  })
})
