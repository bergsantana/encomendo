import { expect, test, type Page } from '@playwright/test'

import { mockStore } from './store-mock'
import { addButton, expectNoOverflow } from './store-styles-support'

// "Aparência da loja" (ADR 0037) on the store page, against `vite preview` with the API mocked: the header's
// controls never overlap or push the page sideways at phone and tablet widths, the owner's banner shade keeps the
// style's text scrim, and the footer stays clear of the cart bar. Run in `store` and `store-phone`; each test sets
// the widths it needs.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const header = {
  brand: 'logo_name',
  links: [
    { label: 'Kits prontos', target: 'kits' },
    { label: 'Acompanhar', target: 'tracking' },
    { label: 'Contato', target: 'footer' },
  ],
  cart: 'text',
  cartLabel: 'Meu carrinho',
}
const footer = { brand: true, about: 'Oficina de motos.', contact: { email: 'oi@alta.com.br' }, social: [] }

interface Box {
  name: string
  left: number
  right: number
  top: number
  bottom: number
}

/** boxes measures the header's parts that are drawn: a part that does not exist is left out. */
async function boxes(page: Page, selectors: Record<string, string>): Promise<Box[]> {
  return page.evaluate((entries) => {
    return Object.entries(entries).flatMap(([name, selector]) =>
      [...document.querySelectorAll(selector)].map((element, index) => {
        const rect = element.getBoundingClientRect()
        return { name: `${name}${index}`, left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom }
      }),
    )
  }, selectors)
}

/** overlaps lists the pairs of boxes that share more than 1 px of area. */
function overlaps(list: Box[]): string[] {
  const found: string[] = []
  for (const [index, a] of list.entries()) {
    for (const b of list.slice(index + 1)) {
      const width = Math.min(a.right, b.right) - Math.max(a.left, b.left)
      const height = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top)
      if (width > 1 && height > 1) found.push(`${a.name} x ${b.name}`)
    }
  }
  return found
}

const parts = {
  logo: '.store-header__initials',
  text: '.store-header__text',
  cart: '.store-header__cart',
  talk: '.store-header__talk',
  menu: '.store-header__menu',
}

test.describe('the store appearance, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  for (const width of [390, 320]) {
    test(`a Custom header with three links and a text cart fits a ${width} px phone in one row of controls`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await mockStore(page, { presentationKey: 'motos_cruiser_1', colour: 'vinho', header, footer })
      await page.goto('/monte')
      await addButton(page, 'Espelho retrovisor').click()
      await expect(page.locator('.store-header__count')).toBeVisible()

      const list = await boxes(page, { ...parts, nav: '.store-header__links' })
      expect(overlaps(list)).toEqual([])
      const byName = (name: string) => list.find((box) => box.name === name) as Box
      // The cart, "Falar com a loja" and the menu share the first row with the logo; the links are under them.
      const [logo, cart, talk, menu, nav] = ['logo0', 'cart0', 'talk0', 'menu0', 'nav0'].map(byName) as [Box, Box, Box, Box, Box]
      for (const control of [cart, talk, menu]) expect(Math.abs(control.top - logo.top), `${control.name} is on the logo's row`).toBeLessThan(logo.bottom - logo.top)
      expect(nav.top).toBeGreaterThanOrEqual(menu.bottom - 1)
      expect(menu.right).toBeLessThanOrEqual(width)
      expect(Math.min(...list.map((box) => box.left))).toBeGreaterThanOrEqual(0)
      await expectNoOverflow(page)
      // "Falar com a loja" keeps its name when only its icon shows.
      await expect(page.getByRole('link', { name: 'Falar com a loja' })).toBeVisible()
      await expect(page.getByRole('link', { name: /Meu carrinho/ })).toBeVisible()
    })
  }

  test('the header links never run over the cart at 768 px', async ({ page }) => {
    await page.setViewportSize({ width: 768, height: 900 })
    await mockStore(page, { presentationKey: 'motos_cruiser_1', colour: 'vinho', header, footer })
    await page.goto('/')
    await expect(page.locator('.store-header__link').first()).toBeVisible()

    const list = await boxes(page, { ...parts, link: '.store-header__link' })
    expect(overlaps(list)).toEqual([])
    await expectNoOverflow(page)
  })

  test('the header links scroll inside their own box instead of overlapping on a band too narrow for them', async ({ page }) => {
    await page.setViewportSize({ width: 960, height: 900 })
    const many = { ...header, links: [...header.links, { label: 'Falar sobre a nossa oficina', target: 'about' }] }
    await mockStore(page, { presentationKey: 'motos_cruiser_1', colour: 'vinho', header: many, footer })
    await page.goto('/')
    await expect(page.locator('.store-header__link').first()).toBeVisible()

    const list = await boxes(page, { ...parts, nav: '.store-header__links' })
    expect(overlaps(list)).toEqual([])
    await expectNoOverflow(page)
  })

  test('keeps the style\'s text scrim behind the banner text when the owner darkens the photo', async ({ page }) => {
    await mockStore(page, { presentationKey: 'motos_cruiser_1', colour: 'vinho', cover: true, photos: true, hero: { title: 'Sua moto, suas regras', text: 'Peças sob encomenda.', cta: 'kits', shade: 40 } })
    await page.goto('/')

    const panel = page.locator('.hero__panel')
    await expect(panel).toBeVisible()
    await expect(page.locator('.hero__shade')).toHaveCount(1)
    const background = await panel.evaluate((element) => getComputedStyle(element).backgroundColor)
    expect(background, 'the text panel keeps its graphite scrim').not.toBe('rgba(0, 0, 0, 0)')
    expect(background).not.toBe('transparent')
  })

  test('the footer is never covered by the cart bar', async ({ page }) => {
    await mockStore(page, { colour: 'vinho', footer })
    await page.goto('/monte')
    await addButton(page, 'Espelho retrovisor').click()
    const bar = page.locator('.cart-bar')
    await expect(bar).toBeVisible()

    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
    const footerBox = await page.locator('footer#rodape').boundingBox()
    const barBox = await bar.boundingBox()
    expect(footerBox, 'the footer is drawn').not.toBeNull()
    expect(barBox, 'the bar is drawn').not.toBeNull()
    expect((footerBox?.y ?? 0) + (footerBox?.height ?? 0), 'the footer ends above the bar').toBeLessThanOrEqual((barBox?.y ?? 0) + 1)
  })
})
