import { expect, test, type Page } from '@playwright/test'

import { mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized, fillDocument, validCpf } from './support'

// "Quero receber novidades da loja pelo WhatsApp" on Finalizar (ADR 0043, phase
// 5), against `vite preview` with the API mocked (e2e/store-mock.ts), in two
// projects: `store` at desktop width and `store-phone` at 390 x 844 with touch.
// The box is unchecked, has the words of the approved privacy notice, a hint that
// names the store, and only shows on a store that sends campaigns. The real
// server is covered by the real-stack specs of step 21.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const box = 'Quero receber novidades da loja pelo WhatsApp'

/** toFinalizar puts the mirror in the cart and opens Finalizar. */
async function toFinalizar(page: Page): Promise<void> {
  await page.goto('/monte')
  await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
  await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
  await page.getByRole('button', { name: 'Continuar' }).click()
  await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
}

async function place(page: Page): Promise<void> {
  await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
  await page.getByLabel('WhatsApp', { exact: true }).fill('(92) 99123-4567')
  await fillDocument(page, validCpf)
  await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
}

test.describe('the aceite de novidades on Finalizar, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('shows the box unchecked under "Seus dados", with the privacy notice\'s words and a hint that names the store', async ({ page }) => {
    await mockStore(page, { asksWhatsappNews: true })
    await toFinalizar(page)

    const group = page.getByRole('group', { name: 'Seus dados' })
    const checkbox = group.getByRole('checkbox', { name: box })
    await expect(checkbox).toBeVisible()
    await expect(checkbox).not.toBeChecked()
    await expect(checkbox).toHaveAccessibleDescription('Alta RPM envia ofertas e novidades pelo WhatsApp. Para parar, é só responder Parar.')
    await expectThumbSized(48, group.locator('label', { hasText: box }))
    await expectNoSideScroll(page)
  })

  test('sends `whatsappNews: true` only when it is checked', async ({ page }) => {
    const mock = await mockStore(page, { asksWhatsappNews: true })
    await toFinalizar(page)
    await page.getByRole('checkbox', { name: box }).check()

    await place(page)

    expect(mock.orders).toHaveLength(1)
    expect(mock.orders[0]?.body.whatsappNews).toBe(true)
    // Rule 7: the confirmation says nothing of the campaigns.
    await expect(page.getByText(/novidades/i)).toHaveCount(0)
  })

  test('sends nothing about it when the box is left alone: unchecked is never a stop', async ({ page }) => {
    const mock = await mockStore(page, { asksWhatsappNews: true })
    await toFinalizar(page)

    await place(page)

    expect(mock.orders).toHaveLength(1)
    expect(mock.orders[0]?.body).not.toHaveProperty('whatsappNews')
  })

  test('has no box on a store that does not send campaigns', async ({ page }) => {
    const mock = await mockStore(page)
    await toFinalizar(page)

    await expect(page.getByRole('checkbox')).toHaveCount(0)
    await expect(page.getByText(box)).toHaveCount(0)
    await place(page)
    expect(mock.orders[0]?.body).not.toHaveProperty('whatsappNews')
  })

  test('the store page itself never mentions the campaigns', async ({ page }) => {
    await mockStore(page, { asksWhatsappNews: true })
    await page.goto('/')

    await expect(page.getByText(/novidades|campanha/i)).toHaveCount(0)
  })
})
