import { expect, test, type Page } from '@playwright/test'

import { ids, mockStore } from './store-mock'
import {
  addButton,
  expectBothItems,
  expectNoBrokenImages,
  expectNoOverflow,
  expectOnly,
  expectPinnedToBottom,
  heroOf,
  heroTitle,
  isWide,
  openStyled,
  styles,
  type StyleCase,
} from './store-styles-support'
import { fillDocument, validCpf } from './support'

// The three store styles (ADR 0036), against `vite preview` with the API mocked (e2e/store-mock.ts), in two
// projects: `store` at desktop width and `store-phone` at 390 x 844 with touch. Each style is tried on the same
// store: the landmarks, the fit question first, the way each narrows the catalog, an anonymous order, a page with
// no photos, and no sideways scroll. The real server is covered by the real-stack store specs.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

/** pickCategory narrows the catalog to "Capas" the way the style offers it at this width. */
async function pickCategory(page: Page, style: StyleCase): Promise<void> {
  if (style.key === 'motos_cruiser_1') {
    // The tiles come before the chips, which hold the same names.
    await page.getByRole('list').filter({ hasNot: page.getByRole('button', { name: 'Todas' }) }).getByRole('button', { name: 'Capas', exact: true }).click()
    return
  }
  if (style.key === 'motos_cruiser_2') {
    const rail = page.getByRole('navigation', { name: 'Catálogo de peças' })
    if (!isWide(page)) await rail.getByText('Catálogo de peças').click()
    await rail.getByRole('button', { name: 'Capas' }).click()
    return
  }
  await page.getByRole('list', { name: 'Categorias' }).getByRole('button', { name: 'Capas' }).click()
}

test.describe('the store styles, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  for (const style of styles) {
    test.describe(style.name, () => {
      test('shows its landmarks: the styled frame, the hero heading and the hero button', async ({ page }) => {
        await openStyled(page, style)

        await expect(page.locator(`[data-presentation="${style.key}"]`)).toHaveCount(1)
        await expect(page.getByRole('banner').getByRole('heading', { name: 'Alta RPM' })).toBeVisible()
        const hero = heroOf(page)
        await expect(hero.getByRole('heading', { name: heroTitle })).toBeVisible()
        await expect(hero.getByText('Peças e kits montados sob encomenda para a sua moto.')).toBeVisible()
        // The button's words are fixed per target, never the owner's.
        await expect(hero.getByRole('link', { name: 'Ver kits prontos', exact: true })).toBeVisible()
        await expectNoOverflow(page)
      })

      test('asks the fit question first; a value narrows the catalog and "Ver tudo" shows all again', async ({ page }) => {
        const store = await openStyled(page, style, { filter: true, hero: { ...{ title: heroTitle, text: 'Peças.' }, cta: 'fit' } })
        const sport = style.key === 'motos_sport'
        const ask = sport ? page.getByRole('combobox', { name: 'Qual a sua moto?' }) : page.getByRole('button', { name: 'XRE 300' })

        // Before a choice the question is all there is: no catalog was even read.
        await expect(ask).toBeVisible()
        // The hero's fit button is the control itself on Esportiva (the select sits in the hero): never a second one.
        if (sport) {
          await expect(heroOf(page).getByRole('button', { name: 'Qual a sua moto?' })).toHaveCount(0)
          await expect(heroOf(page).getByRole('combobox', { name: 'Qual a sua moto?' })).toBeVisible()
        } else {
          await expect(heroOf(page).getByRole('button', { name: 'Qual a sua moto?' })).toBeVisible()
        }
        await expect(addButton(page, 'Espelho retrovisor')).toHaveCount(0)
        expect(store.catalogReads).toHaveLength(0)

        if (sport) await ask.selectOption({ label: 'XRE 300' })
        else await ask.click()
        // XRE 300 has no mirror: the catalog is narrowed to what serves it.
        await expect(addButton(page, 'Capa de banco')).toBeVisible()
        await expect(addButton(page, 'Espelho retrovisor')).toHaveCount(0)
        expect(store.catalogReads).toEqual([ids.xre])

        await page.getByRole('button', { name: 'Ver tudo' }).click()
        await expectBothItems(page)
        expect(store.catalogReads.at(-1)).toBeNull()
      })

      test('narrows by category the way its layout offers it', async ({ page }) => {
        await openStyled(page, style)
        await expectBothItems(page)

        await pickCategory(page, style)
        await expectOnly(page, 'Capa de banco')
        await expectNoOverflow(page)
      })

      test('places an anonymous order, with the date on the cart bar or the order column', async ({ page }) => {
        const store = await openStyled(page, style)
        const wide = isWide(page)

        await addButton(page, 'Espelho retrovisor').click()
        const summary = page.getByRole('complementary', { name: 'Resumo do pedido' })
        await expect(summary).toContainText('Pronto até sáb., 12/12/2026')
        if (wide) {
          // Where the order column shows the order the bar steps aside: one summary, not two.
          await expect(summary).toHaveCount(1)
          await expect(page.getByText('Se o pedido for pago hoje.', { exact: true })).toBeHidden()
        } else {
          await expect(page.getByText('Se o pedido for pago hoje.', { exact: true })).toBeVisible()
          await expectPinnedToBottom(page, summary)
        }
        await expectNoOverflow(page)

        await summary.getByRole('link', { name: 'Ver pedido' }).or(summary.getByRole('button', { name: 'Ver pedido' })).click()
        await expect(page.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
        await page.getByRole('button', { name: 'Continuar' }).click()
        await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
        await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
        await fillDocument(page, validCpf)
        await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

        await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
        expect(store.orders).toHaveLength(1)
        expect(store.orders[0]?.body).toMatchObject({ handover: 'pickup', expected: { totalCents: 8000, readyBy: '2026-12-12' } })
      })

      test('with no cover and no photos the hero is a flat block and every tile and card falls back to text', async ({ page }) => {
        await openStyled(page, style, { cover: false, photos: false })

        const hero = heroOf(page)
        await expect(hero.locator('img')).toHaveCount(0)
        const heading = hero.getByRole('heading', { name: heroTitle })
        await expect(heading).toBeVisible()
        // The heading reads on the flat ground: white on the owner's colour, at least 4.5:1.
        const ratio = await heading.evaluate((element) => {
          const channels = (colour: string) => (colour.match(/\d+(\.\d+)?/g) ?? []).slice(0, 3).map(Number)
          const luminance = ([red, green, blue]: number[]) => {
            const [r, g, b] = [red, green, blue].map((value) => {
              const channel = (value ?? 0) / 255
              return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
            })
            return 0.2126 * (r ?? 0) + 0.7152 * (g ?? 0) + 0.0722 * (b ?? 0)
          }
          const panel = element.closest('section') ?? element
          const [light, dark] = [luminance(channels(getComputedStyle(element).color)), luminance(channels(getComputedStyle(panel).backgroundColor))].sort((a, b) => b - a)
          return ((light ?? 0) + 0.05) / ((dark ?? 0) + 0.05)
        })
        expect(ratio).toBeGreaterThanOrEqual(4.5)

        // Cards say their name and price in words; the categories are text too.
        await expect(page.getByRole('heading', { name: 'Espelho retrovisor' })).toBeVisible()
        await expect(page.getByRole('heading', { name: 'Capa de banco' })).toBeVisible()
        await expect(page.getByRole('button', { name: 'Retrovisores' }).first()).toBeVisible()
        await expect(page.locator('img')).toHaveCount(0)
        await expectNoBrokenImages(page)
      })

      test('keeps the order reachable when the catalog cannot be read again', async ({ page }) => {
        await openStyled(page, style, { filter: true })
        if (style.key === 'motos_sport') await page.getByRole('combobox', { name: 'Qual a sua moto?' }).selectOption({ label: 'CG 160' })
        else await page.getByRole('button', { name: 'CG 160' }).click()
        await addButton(page, 'Espelho retrovisor').click()
        const summary = page.getByRole('complementary', { name: 'Resumo do pedido' })
        await expect(summary).toContainText('Pronto até')

        // The next read fails: the catalog's place says so, and the order stays where the client left it.
        await page.route('**/api/v1/store/catalog*', (route) => route.fulfill({ status: 500, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title: 'Erro', status: 500, code: 'internal' }) }))
        await page.getByRole('button', { name: 'Ver tudo' }).click()
        await expect(page.getByRole('alert')).toBeVisible()
        await expect(summary).toHaveCount(1)
        await expect(summary).toBeVisible()
        await expect(summary.getByRole('link', { name: 'Ver pedido' }).or(summary.getByRole('button', { name: 'Ver pedido' }))).toBeVisible()
      })

      test('marks the current path by word and weight, never with a filled button of its own', async ({ page }) => {
        await openStyled(page, style)
        const main = page.getByRole('main')
        const heroButton = heroOf(page).getByRole('link', { name: 'Ver kits prontos', exact: true })
        const filled = await heroButton.evaluate((element) => getComputedStyle(element).backgroundColor)

        // Everything the page offers as "Kits prontos" or "Monte o seu" outside the hero, in the rail, the paths or the filter column.
        const paths = main.getByRole('link', { name: /^(Kits prontos|Monte o seu)$/ })
        const visible = await paths.evaluateAll((links) => links.filter((link) => link.getClientRects().length > 0).map((link) => ({ name: link.textContent?.trim() ?? '', background: getComputedStyle(link).backgroundColor, current: link.getAttribute('aria-current') })))
        for (const path of visible) expect(path.background, `${path.name} is not a filled button`).not.toBe(filled)
        // The home shows "Monte o seu", so that is the current one wherever the paths are drawn.
        for (const path of visible.filter((entry) => entry.name === 'Kits prontos')) expect(path.current).toBeNull()
        for (const path of visible.filter((entry) => entry.name === 'Monte o seu')) expect(path.current).toBe('page')
      })

      test('has no second copy of "Kits prontos" beside the catalog rail', async ({ page }) => {
        // Only Clássica draws a rail, and only a wide page draws it as a column.
        if (style.key !== 'motos_cruiser_2' || !isWide(page)) return
        await openStyled(page, style)

        await expect(page.getByRole('link', { name: 'Kits prontos', exact: true })).toHaveCount(1)
        await expect(page.getByRole('navigation', { name: 'Catálogo de peças' }).getByRole('link', { name: 'Kits prontos', exact: true })).toBeVisible()
      })

      test('has no sideways scroll, with a fit chosen and an item in the order', async ({ page }) => {
        const [first, ...rest] = (page.viewportSize()?.width ?? 0) < 700 ? [390, 320] : [page.viewportSize()?.width ?? 1280, 900]
        await page.setViewportSize({ width: first ?? 390, height: 720 })
        await openStyled(page, style, { filter: true })
        if (style.key === 'motos_sport') await page.getByRole('combobox', { name: 'Qual a sua moto?' }).selectOption({ label: 'CG 160' })
        else await page.getByRole('button', { name: 'CG 160' }).click()
        await addButton(page, 'Espelho retrovisor').click()
        await expect(page.getByRole('complementary', { name: 'Resumo do pedido' })).toContainText('Pronto até')
        await expectNoOverflow(page)

        // The same page, narrower: a window dragged to the next width reflows without a reload.
        for (const width of rest) {
          await page.setViewportSize({ width, height: 720 })
          await expect(page.getByRole('complementary', { name: 'Resumo do pedido' })).toContainText('Pronto até')
          await expectNoOverflow(page)
        }
      })
    })
  }

  test('Esportiva narrows through its filter column on a wide page and its Filtrar sheet on a phone', async ({ page }) => {
    const esportiva = styles.find((style) => style.key === 'motos_sport')
    if (esportiva === undefined) throw new Error('the Esportiva style is missing from the specs')
    await openStyled(page, esportiva)

    if (isWide(page)) {
      await expect(page.getByRole('button', { name: /^Filtrar/ })).toBeHidden()
      await page.getByRole('complementary', { name: 'Filtros' }).getByRole('button', { name: 'Capas' }).click()
      await expectOnly(page, 'Capa de banco')
      await expect(page.getByRole('list', { name: 'Categorias' }).getByRole('button', { name: 'Capas' })).toHaveAttribute('aria-pressed', 'true')
      return
    }

    await expect(page.getByRole('complementary', { name: 'Filtros' })).toBeHidden()
    await page.getByRole('button', { name: 'Filtrar', exact: true }).click()
    const sheet = page.getByRole('dialog', { name: 'Filtros' })
    await expect(sheet).toBeVisible()
    // The sheet is a screen of its own: it covers the viewport, not just the page's container.
    await expect
      .poll(async () => {
        const [box, viewport] = [await sheet.boundingBox(), page.viewportSize()]
        return box !== null && viewport !== null && box.x <= 1 && box.y <= 1 && box.width >= viewport.width - 1 && box.height >= viewport.height - 1
      })
      .toBe(true)
    await expectNoOverflow(page)
    await sheet.getByRole('button', { name: 'Capas' }).click()
    await sheet.getByRole('button', { name: 'Ver resultados' }).click()
    await expect(sheet).toBeHidden()
    await expectOnly(page, 'Capa de banco')
    await expect(page.getByRole('button', { name: 'Filtrar (1)' })).toBeVisible()
  })

  test('Esportiva lists its filters after the catalog heading on a wide page', async ({ page }) => {
    const esportiva = styles.find((style) => style.key === 'motos_sport')
    if (esportiva === undefined) throw new Error('the Esportiva style is missing from the specs')
    await openStyled(page, esportiva)
    // The filter column is a wide-page layout.
    if (!isWide(page)) return

    // Reading order is the DOM order: "Monte o seu" comes before the "Categorias" and "Filtrar" headings of the column.
    const order = await page.evaluate(() =>
      [...document.querySelectorAll('h1, h2, h3')].filter((heading) => heading.getClientRects().length > 0).map((heading) => `${heading.tagName.toLowerCase()} ${heading.textContent?.trim()}`),
    )
    expect(order.indexOf('h2 Monte o seu')).toBeGreaterThanOrEqual(0)
    expect(order.indexOf('h2 Monte o seu')).toBeLessThan(order.indexOf('h3 Categorias'))
    expect(order.indexOf('h2 Monte o seu')).toBeLessThan(order.indexOf('h3 Filtrar'))
    // The column still sits left of the grid.
    const [column, grid] = await Promise.all([page.getByRole('complementary', { name: 'Filtros' }).boundingBox(), page.getByRole('heading', { name: 'Monte o seu' }).boundingBox()])
    expect(column?.x ?? 99999).toBeLessThan(grid?.x ?? 0)
  })

  test('the style ground fills a short page: the frame is at least as tall as the window', async ({ page }) => {
    for (const style of [...styles, { name: 'Padrão', key: '' }]) {
      await mockStore(page, { published: false, colour: 'vinho', ...(style.key === '' ? {} : { presentationKey: style.key }) })
      await page.goto('/')
      await expect(page.getByText('Loja em preparação')).toBeVisible()
      const sizes = await page.locator('.enc-store').evaluate((frame) => ({ frame: frame.getBoundingClientRect().height, window: window.innerHeight }))
      expect(sizes.frame, `${style.name}: frame height on a ${sizes.window} px window`).toBeGreaterThanOrEqual(sizes.window)
    }
  })

  test('a style the page does not know reads as Padrão, with no styled frame', async ({ page }) => {
    await mockStore(page, { presentationKey: 'constructor', hero: { title: heroTitle, text: 'Peças.', cta: 'kits' } })
    await page.goto('/')

    await expect(page.getByRole('heading', { name: 'Alta RPM' })).toBeVisible()
    await expect(page.getByText('Escolha um kit montado pela loja.')).toBeVisible()
    await expect(page.locator('[data-presentation]')).toHaveCount(0)
    await expect(page.getByRole('heading', { name: heroTitle })).toHaveCount(0)
  })

  test('Padrão shows the ready date on its cart bar', async ({ page }) => {
    await mockStore(page)
    await page.goto('/')
    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()

    const bar = page.getByRole('complementary', { name: 'Resumo do pedido' })
    await expect(bar).toContainText('Pronto até sáb., 12/12/2026')
    await expect(bar).toContainText('Se o pedido for pago hoje.')
    await expect(page.locator('[data-presentation]')).toHaveCount(0)
  })
})
