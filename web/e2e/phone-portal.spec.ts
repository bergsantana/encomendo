import { expect, test } from '@playwright/test'

import { fillPortalTabs, seedPortalCatalog, storeOrigin, switchOnPortal } from './m7-support'
import { apiSession, createStore, expectNoSideScroll, expectSheetFits, expectThumbSized, mailpitUrl, openMenu, signUp, unique } from './support'

// Página da loja at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch, against the real stack. The owner
// reaches it through the menu drawer, marks the catalog No portal on the
// cards, fills every tab with nothing sideways and 48 px controls, reads the
// preview in its full-screen sheet and publishes. The same builder runs at
// desktop width in portal.spec.ts. One sign-up (the API allows 10 an hour per
// IP, ADR 0021; see admin.spec.ts).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('an owner builds and publishes the page from a phone', async ({ page, request }) => {
    const owner = unique('fonepor')
    const description = 'Escapamentos e filtros para a sua moto'

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Oficina Fone', owner.slug)
    const api = await apiSession(request, owner.email)
    const catalog = await seedPortalCatalog(api, false)
    await page.reload()

    // Catálogo: the "No portal" switches are thumb-sized on the cards.
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Catálogo', exact: true }).click()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('switch', { name: `Mostrar ${catalog.item} na página da loja` }))
    await switchOnPortal(page, catalog.item)
    await switchOnPortal(page, catalog.secondItem)
    await page.getByRole('tab', { name: /^Kits/ }).click()
    await switchOnPortal(page, catalog.kit)

    // The menu drawer leads to the builder; the preview is hidden behind its button.
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Página da loja', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByText(`${owner.slug}.localhost`)).toBeVisible()
    await expect(page.getByRole('img', { name: 'Prévia da página da loja' })).toBeHidden()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Publicar', exact: true }), page.getByRole('button', { name: 'Ver prévia' }), page.getByRole('tab', { name: 'Modelo' }), page.getByRole('tab', { name: 'Pagamento' }))

    await fillPortalTabs(page, description)
    for (const tab of ['Modelo', 'Identidade e cores', 'Cabeçalho', 'Banner principal', 'Faixa', 'Catálogo', 'Rodapé', 'Informações', 'Pagamento']) {
      await page.getByRole('tab', { name: tab }).click()
      await expectNoSideScroll(page)
    }
    await page.getByRole('tab', { name: 'Pagamento' }).click()
    await expectThumbSized(48, page.getByLabel('Tipo'), page.getByLabel('Chave', { exact: true }), page.getByLabel('Nome de quem recebe'), page.getByRole('button', { name: 'Salvar' }))

    // The preview is a full-screen sheet with the "Kits prontos" choice (the Padrão home lists the kits only after it is chosen) and the typed description.
    await page.getByRole('button', { name: 'Ver prévia' }).click()
    const sheet = await expectSheetFits(page, 'Prévia da página', ['Fechar'])
    await expect(sheet.getByText('Kits prontos')).toBeVisible()
    await expect(sheet.getByText(description)).toBeVisible()
    await sheet.getByRole('button', { name: 'Fechar' }).click()
    await expect(sheet).toBeHidden()

    // Publicar asks first, in a sheet whose buttons stay on screen.
    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    const ask = await expectSheetFits(page, 'Publicar a página da loja?', ['Publicar', 'Voltar'])
    await ask.getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página publicada.' })).toBeVisible()
    await expect(page.getByText('No ar', { exact: true })).toBeVisible()

    // The store host answers, on the same phone.
    await page.goto(storeOrigin(owner.slug))
    await expect(page.getByRole('heading', { name: 'Oficina Fone' })).toBeVisible()
    await expect(page.getByText(description)).toBeVisible()
    await expectNoSideScroll(page)
  })
})
