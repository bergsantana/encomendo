import { expect, test, type Page } from '@playwright/test'

import { ids, mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized, fillDocument, validCpf } from './support'

// The measuring notice and the arrival from an ad (ADR 0043, phase 4), against
// `vite preview` with the API mocked (e2e/store-mock.ts), in two projects:
// `store` at desktop width and `store-phone` at 390 x 844 with touch. The real
// server is covered by the real-stack specs of step 18.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const adId = '0190f3c4-5e1a-7b2c-8d3e-00000000f9a1'
const clickId = 'IwAR0abc_-xyz'
const adLink = `/monte?item=${ids.mirror}&fbclid=${clickId}&utm_source=meta&utm_medium=paid&utm_campaign=${adId}`

/**
 * closeItem closes the item's detail an ad's link opens. It is a modal sheet over the page, the notice included, as every
 * sheet of the store page is; the notice answers once it is closed.
 */
async function closeItem(page: Page): Promise<void> {
  const detail = page.getByRole('dialog', { name: 'Espelho retrovisor' })
  await expect(detail).toBeVisible()
  await detail.getByRole('button', { name: 'Fechar' }).click()
  await expect(detail).toHaveCount(0)
}

/** placeOrder puts the mirror in the cart and finishes Finalizar for a pickup order. */
async function placeOrder(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
  await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
  await page.getByRole('button', { name: 'Continuar' }).click()
  await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
  await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
  await fillDocument(page, validCpf)
  await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
}

const stored = (page: Page, key: string) => page.evaluate((name) => localStorage.getItem(`encomendo:store:altarpm:${name}`), key)

test.describe('the measuring notice, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('is a bar at the foot that does not block the page, with Recusar and Aceitar alike, and nothing stored yet', async ({ page }) => {
    await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto('/')

    const bar = page.getByRole('region', { name: 'Medição dos anúncios' })
    await expect(bar).toBeVisible()
    await expect(bar).toContainText('Usamos dados da sua visita e do seu pedido para medir os anúncios desta loja no Facebook e no Instagram.')
    await expect(bar.getByRole('link', { name: 'Saiba mais' })).toHaveAttribute('href', '/privacidade#medicao')
    await expectNoSideScroll(page)

    const refuse = bar.getByRole('button', { name: 'Recusar' })
    const accept = bar.getByRole('button', { name: 'Aceitar' })
    await expectThumbSized(48, refuse, accept)
    const [a, b] = [await refuse.boundingBox(), await accept.boundingBox()]
    expect(a?.width).toBe(b?.width)
    expect(a?.height).toBe(b?.height)

    // Fixed at the bottom of the screen, whatever the scroll.
    const viewport = page.viewportSize()
    const box = await bar.boundingBox()
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBeCloseTo(viewport?.height ?? 0, 0)

    // The page behind it still works: the client browses without answering.
    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await expect(page.getByRole('heading', { name: 'Monte o seu' })).toBeVisible()
    await expect(bar).toBeVisible()
    expect(await stored(page, 'measurement-answer')).toBeNull()
    expect(await stored(page, 'measurement-arrival')).toBeNull()
  })

  test('is above the cart bar, and leaves the end of the page reachable', async ({ page }) => {
    await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()

    const bar = page.getByRole('region', { name: 'Medição dos anúncios' })
    const cart = page.getByRole('complementary', { name: 'Resumo do pedido' })
    await expect(cart).toBeVisible()
    const [consent, order] = [await bar.boundingBox(), await cart.boundingBox()]
    expect((consent?.y ?? 0) + (consent?.height ?? 0)).toBeLessThanOrEqual((order?.y ?? 0) + 1)
    await expectNoSideScroll(page)

    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
    const link = await page.getByRole('link', { name: 'Privacidade' }).boundingBox()
    expect((link?.y ?? 0) + (link?.height ?? 0)).toBeLessThanOrEqual((consent?.y ?? 0) + 1)
  })

  test('does not open on the privacy notice, and the foot links lead there', async ({ page }) => {
    await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto('/')

    await page.getByRole('link', { name: 'Privacidade' }).click()
    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM', level: 2 })).toBeVisible()
    await expect(page.getByRole('region', { name: 'Medição dos anúncios' })).toHaveCount(0)
    await expectNoSideScroll(page)
  })

  test('takes fbclid and utm_* off the address, asks "Qual a sua moto?" first and opens the item after the answer', async ({ page }) => {
    await mockStore(page, { measuresAds: true, privacyNotice: true, filter: true })
    await page.goto(adLink)

    await expect(page.getByText('Qual a sua moto?')).toBeVisible()
    const address = new URL(page.url())
    expect(address.pathname).toBe('/')
    expect(address.searchParams.get('item')).toBe(ids.mirror)
    expect(address.search).not.toMatch(/fbclid|utm_/)
    expect(await stored(page, 'measurement-arrival')).toBeNull()

    await page.getByRole('button', { name: 'CG 160' }).click()
    await expect(page.getByRole('dialog')).toContainText('Espelho retrovisor')
    expect(new URL(page.url()).pathname).toBe('/monte')
    expect(new URL(page.url()).searchParams.get('item')).toBe(ids.mirror)
    await expectNoSideScroll(page)
  })

  test('"Aceitar" keeps the arrival and sends it with the order, with the click id and the ad', async ({ page }) => {
    const store = await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto(adLink)
    await closeItem(page)

    await page.getByRole('region', { name: 'Medição dos anúncios' }).getByRole('button', { name: 'Aceitar' }).click()
    await expect(page.getByText('Preferência salva.')).toBeVisible()
    expect(JSON.parse((await stored(page, 'measurement-arrival')) ?? 'null')).toMatchObject({ fbclid: clickId, utm: { source: 'meta', medium: 'paid', campaign: adId } })
    expect(JSON.parse((await stored(page, 'measurement-answer')) ?? 'null')).toMatchObject({ answer: 'accepted' })

    await placeOrder(page)

    expect(store.orders).toHaveLength(1)
    expect(store.orders[0]?.body.measurement).toMatchObject({ consent: true, fbclid: clickId, utm: { campaign: adId } })
    expect(JSON.stringify(store.orders[0]?.body.measurement)).not.toMatch(/529|Ana|Souza/)
    await expectNoSideScroll(page)
  })

  test('"Recusar" drops the arrival and the order carries nothing about the measuring', async ({ page }) => {
    const store = await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto(adLink)
    await closeItem(page)

    await page.getByRole('region', { name: 'Medição dos anúncios' }).getByRole('button', { name: 'Recusar' }).click()
    await expect(page.getByText('Preferência salva.')).toBeVisible()
    expect(await stored(page, 'measurement-arrival')).toBeNull()
    expect(JSON.parse((await stored(page, 'measurement-answer')) ?? 'null')).toMatchObject({ answer: 'refused' })

    await placeOrder(page)
    expect(store.orders[0]?.body).not.toHaveProperty('measurement')
  })

  test('with no answer the order carries nothing, and nothing was stored', async ({ page }) => {
    const store = await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto(adLink)
    await closeItem(page)
    await placeOrder(page)

    expect(store.orders[0]?.body).not.toHaveProperty('measurement')
    expect(await stored(page, 'measurement-answer')).toBeNull()
    expect(await stored(page, 'measurement-arrival')).toBeNull()
  })

  test('"Preferências de privacidade" opens the bar with the choice made, and a remembered answer is not asked again', async ({ page }) => {
    await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto('/')
    await page.getByRole('region', { name: 'Medição dos anúncios' }).getByRole('button', { name: 'Recusar' }).click()
    await page.getByRole('button', { name: 'Fechar' }).click()

    await page.reload()
    await expect(page.getByRole('region', { name: 'Medição dos anúncios' })).toHaveCount(0)

    const preferences = page.getByRole('button', { name: 'Preferências de privacidade' })
    await expectThumbSized(48, preferences)
    await preferences.click()
    const bar = page.getByRole('region', { name: 'Medição dos anúncios' })
    await expect(bar).toContainText('Você recusou a medição dos anúncios.')
    await expectNoSideScroll(page)

    await bar.getByRole('button', { name: 'Aceitar' }).click()
    await expect(page.getByText('Preferência salva.')).toBeVisible()
    expect(JSON.parse((await stored(page, 'measurement-answer')) ?? 'null')).toMatchObject({ answer: 'accepted' })
  })

  test('on a phone the bar is at most 40% of the screen and a focused field on Finalizar scrolls clear of it', async ({ page }, info) => {
    test.skip(info.project.name !== 'store-phone', 'the phone\'s small screen is what this guards')
    await mockStore(page, { measuresAds: true, privacyNotice: true })
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()
    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()

    const bar = page.getByRole('region', { name: 'Medição dos anúncios' })
    await expect(bar).toBeVisible()
    const viewport = page.viewportSize()
    expect((await bar.boundingBox())?.height ?? 0).toBeLessThanOrEqual((viewport?.height ?? 0) * 0.4 + 1)

    // A focus by the keyboard (or by the browser, as a phone does when a field is tapped) scrolls the field into view.
    for (const field of [page.getByLabel('Nome', { exact: true }), page.getByLabel('E-mail'), page.getByLabel('Observação para a loja'), page.getByRole('button', { name: 'Fazer pedido e pagar' })]) {
      await page.evaluate(() => window.scrollTo(0, 0))
      await field.evaluate((element) => (element as HTMLElement).focus())
      const [at, over] = [await field.boundingBox(), await bar.boundingBox()]
      expect((at?.y ?? 0) + (at?.height ?? 0), 'the field ends above the bar').toBeLessThanOrEqual((over?.y ?? 0) + 1)
      expect(at?.y ?? 0, 'and is on the screen').toBeGreaterThanOrEqual(0)
    }
  })

  test('a store that does not measure shows only "Privacidade"', async ({ page }) => {
    await mockStore(page, { privacyNotice: true })
    await page.goto('/')

    await expect(page.getByRole('link', { name: 'Privacidade' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Preferências de privacidade' })).toHaveCount(0)
    await expect(page.getByRole('region', { name: 'Medição dos anúncios' })).toHaveCount(0)
  })
})
