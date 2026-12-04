import { expect, test } from '@playwright/test'

import { adId, mockPedidoAnuncio, orderUrl } from './pedido-anuncio-mock'

// "Veio do anúncio", the measuring record and "Parar a medição" on the order
// screen at desktop size (ADR 0043, phase 4), against `vite preview` with the
// API mocked (e2e/pedido-anuncio-mock.ts, written from docs/api/openapi.yaml).
// The phone size is in phone-pedido-anuncio.mock.spec.ts and the real server in
// phase 4's real-stack flow (step 18).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the order\'s ad and measuring, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('says which ad it came by, as a link, with the consent record', async ({ page }) => {
    await mockPedidoAnuncio(page)
    await page.goto(orderUrl)

    const block = page.getByRole('region', { name: 'Pedido da loja' })
    await expect(block.getByText('Feito pela página da loja em 28/11/2026')).toBeVisible()
    await expect(block.getByText('Veio do anúncio')).toBeVisible()
    await expect(block.getByRole('link', { name: 'Banco Scrambler' })).toHaveAttribute('href', `/anuncios/${adId}`)
    await expect(block.getByText('Medição dos anúncios: o cliente aceitou em 28/11/2026.')).toBeVisible()
  })

  test('stops the measuring after a question, and the ad and the button go', async ({ page }) => {
    const mock = await mockPedidoAnuncio(page)
    await page.goto(orderUrl)
    const block = page.getByRole('region', { name: 'Pedido da loja' })

    await block.getByRole('button', { name: 'Parar a medição' }).click()
    const dialog = page.getByRole('dialog', { name: 'Parar a medição?' })
    await expect(dialog.getByText('Nada mais deste pedido vai para a Meta, e ele deixa de contar nos resultados do anúncio. O que já foi enviado fica com a Meta.')).toBeVisible()
    await dialog.getByRole('button', { name: 'Parar a medição' }).click()

    await expect(page.getByText('Medição parada.')).toBeVisible()
    await expect(block.getByText('Medição dos anúncios parada em 30/11/2026.')).toBeVisible()
    await expect(block.getByText('Veio do anúncio')).toHaveCount(0)
    await expect(block.getByRole('button', { name: 'Parar a medição' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Histórico' }).click()
    await expect(page.getByText('Ana parou a medição dos anúncios')).toBeVisible()
    expect(mock.stops).toBe(1)
  })

  test('"Voltar" leaves it measuring', async ({ page }) => {
    const mock = await mockPedidoAnuncio(page)
    await page.goto(orderUrl)

    await page.getByRole('button', { name: 'Parar a medição' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Voltar' }).click()

    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(page.getByText('o cliente aceitou em 28/11/2026')).toBeVisible()
    expect(mock.stops).toBe(0)
  })

  test('a viewer reads the record but cannot stop it', async ({ page }) => {
    await mockPedidoAnuncio(page, { role: 'viewer' })
    await page.goto(orderUrl)

    await expect(page.getByText('Medição dos anúncios: o cliente aceitou em 28/11/2026.')).toBeVisible()
    await expect(page.getByText('Veio do anúncio Banco Scrambler')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Banco Scrambler' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Parar a medição' })).toHaveCount(0)
  })

  test('an order from an Interessado\'s form says so, with nothing to stop', async ({ page }) => {
    await mockPedidoAnuncio(page, { via: 'lead_form' })
    await page.goto(orderUrl)

    await expect(page.getByText('Veio do formulário do anúncio')).toBeVisible()
    await expect(page.getByText('Medição dos anúncios')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Parar a medição' })).toHaveCount(0)
  })

  test('names the ad in plain text when the server has Anúncios off', async ({ page }) => {
    await mockPedidoAnuncio(page, { adsOff: true })
    await page.goto(orderUrl)

    await expect(page.getByText('Veio do anúncio Banco Scrambler')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Banco Scrambler' })).toHaveCount(0)
  })
})
