import { expect, test } from '@playwright/test'

import { mockAnuncios } from './anuncios-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Configurações › Anúncios (ADR 0043) at phone size (ADR 0029), in the `phone`
// project of playwright.config.ts: 390 x 844, touch. Like anuncios.mock.spec.ts it
// runs against `vite preview` with the API mocked (e2e/anuncios-mock.ts).
// Nothing may scroll sideways and every control a thumb hits is 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Anúncios at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the drawer leads to Configurações, and "Conectar a Meta" fits the screen and a thumb', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Configurações', exact: true }).click()

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByRole('heading', { name: 'Anúncios', level: 2 })).toBeVisible()
    await ads.getByRole('button', { name: 'Conectar a Meta' }).scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, ads.getByRole('button', { name: 'Conectar a Meta' }))
  })

  test('the three pickers are one under the other, a thumb can hit them, and nothing scrolls sideways', async ({ page }) => {
    await mockAnuncios(page, { connection: 'choosing' })
    await page.goto('/configuracoes?meta=conectado#anuncios')
    const ads = page.getByRole('region', { name: 'Anúncios' })

    const pagePicker = ads.getByLabel('Página do Facebook')
    const account = ads.getByLabel('Conta de anúncios')
    const dataset = ads.getByLabel('Conjunto de dados')
    await pagePicker.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, pagePicker, account, dataset, ads.getByRole('button', { name: 'Salvar' }))
    const [pageBox, accountBox, datasetBox] = [await pagePicker.boundingBox(), await account.boundingBox(), await dataset.boundingBox()]
    expect(accountBox?.y ?? 0).toBeGreaterThan((pageBox?.y ?? 0) + (pageBox?.height ?? 0))
    expect(datasetBox?.y ?? 0).toBeGreaterThan((accountBox?.y ?? 0) + (accountBox?.height ?? 0))

    await pagePicker.selectOption('1001')
    await account.selectOption('act_55')
    await dataset.selectOption('9001')
    await ads.getByRole('button', { name: 'Salvar' }).click()
    await expect(ads.getByText('Alta RPM Acessórios')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('connected: the three names and the two actions stay inside the screen, and "Desconectar" is a full-screen sheet', async ({ page }) => {
    await mockAnuncios(page, { connection: 'connected' })
    await page.goto('/configuracoes')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByText('Alta RPM Acessórios')).toBeVisible()
    await ads.getByRole('button', { name: 'Trocar' }).scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, ads.getByRole('button', { name: 'Trocar' }), ads.getByRole('button', { name: 'Desconectar' }))

    await ads.getByRole('button', { name: 'Desconectar' }).click()
    await expectSheetFits(page, 'Desconectar a Meta?', ['Desconectar', 'Voltar'])
  })

  test('a connection to renew fits the screen, with its button a thumb can hit', async ({ page }) => {
    await mockAnuncios(page, { connection: 'needs_reconnect' })
    await page.goto('/configuracoes')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByText('A Meta pediu para conectar de novo.')).toBeVisible()
    await ads.getByRole('button', { name: 'Conectar a Meta' }).scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, ads.getByRole('button', { name: 'Conectar a Meta' }), ads.getByRole('button', { name: 'Desconectar' }))
  })
})
