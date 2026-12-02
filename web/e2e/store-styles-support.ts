import { expect, type Locator, type Page } from '@playwright/test'

import { mockStore, type StoreMock, type StoreMockOptions } from './store-mock'
import { expectNoSideScroll } from './support'

// Shared setup for the three store styles' specs (store-styles.mock.spec.ts): which styles there are, a
// styled page with the mock's defaults for them, and the checks every style repeats.

/** StyleCase is one store style as the server names it (ADR 0036). */
export interface StyleCase {
  name: string
  key: string
}

/** styles are the three styles the web registry knows. */
export const styles: StyleCase[] = [
  { name: 'Custom', key: 'motos_cruiser_1' },
  { name: 'Clássica', key: 'motos_cruiser_2' },
  { name: 'Esportiva', key: 'motos_sport' },
]

/** heroTitle is the "Capa" title the mock sends; the page shows it as the hero's heading. */
export const heroTitle = 'Sua moto, suas regras'

/** hero is the "Capa" the mock sends: a title, a text and the "Ver kits prontos" button. */
export const hero = { title: heroTitle, text: 'Peças e kits montados sob encomenda para a sua moto.', cta: 'kits', focalPoint: { x: 70, y: 50 } }

/** wideFrom is the width where the styled homes show the order column (a 1100 px container). */
const wideFrom = 1100

/** isWide tells whether the page is as wide as the styled homes' desktop layout. */
export function isWide(page: Page): boolean {
  return (page.viewportSize()?.width ?? 0) >= wideFrom
}

/** openStyled mocks the store in `style` and opens its home, with a cover and photos unless the options say otherwise. */
export async function openStyled(page: Page, style: StyleCase, options: StoreMockOptions = {}): Promise<StoreMock> {
  const store = await mockStore(page, { presentationKey: style.key, colour: 'vinho', hero, cover: true, photos: true, ...options })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: heroTitle })).toBeVisible()
  return store
}

/** heroOf is the hero region, named by its heading. */
export function heroOf(page: Page): Locator {
  return page.getByRole('region', { name: heroTitle })
}

/** addButton is the "Adicionar" button of an item of the mock's catalog. */
export function addButton(page: Page, name: string): Locator {
  return page.getByRole('button', { name: `Adicionar ${name}` })
}

/** expectOnly checks the catalog shows only the item of `shown` among the mock's two items. */
export async function expectOnly(page: Page, shown: 'Espelho retrovisor' | 'Capa de banco'): Promise<void> {
  const hidden = shown === 'Espelho retrovisor' ? 'Capa de banco' : 'Espelho retrovisor'
  await expect(addButton(page, shown)).toBeVisible()
  await expect(addButton(page, hidden)).toHaveCount(0)
}

/** expectBothItems checks the catalog lists both of the mock's items. */
export async function expectBothItems(page: Page): Promise<void> {
  await expect(addButton(page, 'Espelho retrovisor')).toBeVisible()
  await expect(addButton(page, 'Capa de banco')).toBeVisible()
}

/** expectNoBrokenImages checks none of the page's images failed to load or has no size. */
export async function expectNoBrokenImages(page: Page): Promise<void> {
  const broken = await page.evaluate(() => [...document.images].filter((image) => !image.complete || image.naturalWidth === 0).map((image) => image.src))
  expect(broken, 'broken images').toEqual([])
}

/** expectNoOverflow checks the page is no wider than the screen, by the page's own measure and the visual viewport's. */
export async function expectNoOverflow(page: Page): Promise<void> {
  const widths = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, inner: window.innerWidth }))
  expect(widths.scroll, `scrollWidth ${widths.scroll} on a ${widths.inner} px window`).toBeLessThanOrEqual(widths.inner)
  await expectNoSideScroll(page)
}

/** expectPinnedToBottom checks `bar` sits on the viewport's bottom edge, within 1 px, at the top of the page and scrolled down. */
export async function expectPinnedToBottom(page: Page, bar: Locator): Promise<void> {
  for (const scroll of [0, 1]) {
    await page.evaluate((fraction) => window.scrollTo(0, fraction * document.documentElement.scrollHeight), scroll)
    const edge = await bar.evaluate((element) => ({ bottom: element.getBoundingClientRect().bottom, viewport: window.innerHeight }))
    expect(Math.abs(edge.bottom - edge.viewport), `cart bar bottom ${edge.bottom} on a ${edge.viewport} px viewport`).toBeLessThanOrEqual(1)
  }
}
