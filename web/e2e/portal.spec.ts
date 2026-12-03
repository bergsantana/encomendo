import { expect, test } from '@playwright/test'

import { fillPortalTabs, seedPortalCatalog, storeOrigin, switchOnPortal } from './m7-support'
import { apiSession, createStore, mailpitUrl, signUp, unique } from './support'

// The Página da loja builder against the real stack (see admin.spec.ts for how
// to run it). An owner signs up, has an item and a kit that are not on the
// page yet, is refused Publicar until one is marked "No portal", then picks the
// Motos template, a colour, the info and a PIX key, sees the preview follow,
// and publishes: the store host then answers with the page (ADR 0033).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Página da loja against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('an owner marks the catalog No portal, builds the page and publishes it', async ({ page, request }) => {
    const owner = unique('portal')
    const description = 'Escapamentos e filtros para a sua moto'

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Oficina Portal', owner.slug)
    const api = await apiSession(request, owner.email)
    const catalog = await seedPortalCatalog(api, false)

    // Nothing is marked No portal yet, so Publicar is refused and points to Catálogo.
    await page.goto('/pagina-da-loja')
    await expect(page.getByRole('heading', { name: 'Página da loja', exact: true })).toBeVisible()
    await expect(page.getByText(`${owner.slug}.localhost`)).toBeVisible()
    await expect(page.getByText('Em preparação', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByRole('alert')).toContainText('Marque ao menos um item ou kit No portal antes de publicar.')
    await page.getByRole('link', { name: 'Ir para Catálogo' }).click()
    await expect(page).toHaveURL(/\/catalogo$/)

    // The item and the kit go on the page with their "No portal" switches.
    await switchOnPortal(page, catalog.item)
    await switchOnPortal(page, catalog.secondItem)
    await page.getByRole('tab', { name: /^Kits/ }).click()
    await switchOnPortal(page, catalog.kit)

    // The builder: template, colour, info and PIX; the preview follows what is typed.
    await page.goto('/pagina-da-loja')
    await fillPortalTabs(page, description)
    const preview = page.getByRole('img', { name: 'Prévia da página da loja' })
    // With Kits prontos and Monte o seu both on, the Padrão home offers the two choices and shows the kits only after one is chosen (as portal.mock.spec.ts expects).
    await expect(preview.getByText('Kits prontos')).toBeVisible()
    await expect(preview.getByText(description)).toBeVisible()

    // Publicar asks first; then the page is No ar and the store host serves it.
    await page.getByRole('button', { name: 'Publicar', exact: true }).click()
    await page.getByRole('dialog', { name: 'Publicar a página da loja?' }).getByRole('button', { name: 'Publicar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Página publicada.' })).toBeVisible()
    await expect(page.getByText('No ar', { exact: true })).toBeVisible()
    // A reload keeps what was saved.
    await page.reload()
    await page.getByRole('tab', { name: 'Pagamento' }).click()
    await expect(page.getByLabel('Chave', { exact: true })).toHaveValue(/^[0-9a-f-]{36}$/)

    const store = await page.context().newPage()
    await store.goto(storeOrigin(owner.slug))
    await expect(store.getByRole('heading', { name: 'Oficina Portal' })).toBeVisible()
    await expect(store.getByText(description)).toBeVisible()
    // The Motos template made "Moto" the page's first question; "Ver tudo" skips it.
    await expect(store.getByRole('heading', { name: 'Qual a sua moto?' })).toBeVisible()
    // The logo is an API path that redirects to the object store: it loads, so nginx's CSP lets that hop through.
    const logo = store.getByRole('img', { name: 'Logo de Oficina Portal' })
    await expect(logo).toBeVisible()
    await expect.poll(() => logo.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0)
    await store.getByRole('button', { name: 'Ver tudo' }).click()
    await expect(store.getByRole('link', { name: /Kits prontos/ })).toBeVisible()
  })
})
