import { expect, test } from '@playwright/test'

import { mockPedidoAnuncio, orderUrl } from './pedido-anuncio-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// "Veio do anúncio", the measuring record and "Parar a medição" at phone size
// (ADR 0029), in the `phone` project of playwright.config.ts: 390 x 844, touch.
// Like pedido-anuncio.mock.spec.ts it runs against `vite preview` with the API
// mocked (e2e/pedido-anuncio-mock.ts). Nothing may scroll sideways, the button
// is 48 px tall, and the question is a full-screen sheet with its buttons in the
// sticky footer.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the order\'s ad and measuring at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the ad, the record and the button fit one under the other', async ({ page }) => {
    await mockPedidoAnuncio(page)
    await page.goto(orderUrl)

    // On a phone the ad and the measuring sit behind "Dados da conta e do pedido" (admin v2).
    await page.getByText('Dados da conta e do pedido').click()
    const block = page.getByRole('region', { name: 'Pedido da loja' })
    await expect(block.getByText('Veio do anúncio')).toBeVisible()
    await expect(block.getByText('Medição dos anúncios: o cliente aceitou em 28/11/2026.')).toBeVisible()
    await block.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, block.getByRole('button', { name: 'Parar a medição' }), block.getByRole('link', { name: 'Banco Scrambler' }))
  })

  test('"Parar a medição" is a sheet whose buttons stay in reach, and stopping shows "Medição parada."', async ({ page }) => {
    const mock = await mockPedidoAnuncio(page)
    await page.goto(orderUrl)

    await page.getByText('Dados da conta e do pedido').click()
    await page.getByRole('region', { name: 'Pedido da loja' }).getByRole('button', { name: 'Parar a medição' }).click()
    const sheet = await expectSheetFits(page, 'Parar a medição?', ['Parar a medição', 'Voltar'])
    await sheet.getByRole('button', { name: 'Parar a medição' }).click()

    await expect(page.getByText('Medição parada.')).toBeVisible()
    await expect(page.getByText('Medição dos anúncios parada em 30/11/2026.')).toBeVisible()
    await expectNoSideScroll(page)
    expect(mock.stops).toBe(1)
  })
})
