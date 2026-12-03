import { expect, test } from '@playwright/test'

import { mockPedidosEnvio, purchaseUrl } from './pedidos-envio-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// The supplier's "Código de rastreio" in Compras at phone size (ADR 0029, ADR
// 0038), in the `phone` project: 390 x 844, touch. It runs against `vite
// preview` with the API mocked (e2e/pedidos-envio-mock.ts). The dialog is a
// sheet whose buttons stay in reach, the code never scrolls the page
// sideways, and "Enviadas" shows it under the supplier.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the supplier\'s code in Compras at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('"Marcar como em trânsito" is a sheet with the optional carrier and code, and saves them', async ({ page }) => {
    const mock = await mockPedidosEnvio(page)
    await page.goto(purchaseUrl)

    await page.getByRole('button', { name: 'Marcar como em trânsito' }).click()
    const sheet = await expectSheetFits(page, 'Marcar como em trânsito', ['Marcar como em trânsito', 'Voltar'])
    await expect(sheet.getByText('Marcar o pedido de compra C-0012 como em trânsito?')).toBeVisible()
    await expectThumbSized(48, sheet.getByLabel('Transportadora'), sheet.getByLabel('Código de rastreio'), sheet.getByRole('button', { name: 'Marcar como em trânsito' }), sheet.getByRole('button', { name: 'Voltar' }))
    await sheet.getByLabel('Transportadora').selectOption('correios')
    await sheet.getByLabel('Código de rastreio').fill('AA123456789BR')
    await sheet.getByRole('button', { name: 'Marcar como em trânsito' }).click()

    await expect(sheet).toBeHidden()
    expect(mock.inTransit.at(-1)).toMatchObject({ tracking: { carrier: 'correios', trackingCode: 'AA123456789BR' } })
    await expect(page.getByText('Código de rastreio: AA123456789BR (Correios)')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the code can be set later, changed and removed, with thumb-sized buttons', async ({ page }) => {
    const mock = await mockPedidosEnvio(page)
    await page.goto(purchaseUrl)

    await page.getByRole('button', { name: 'Informar código' }).click()
    const sheet = await expectSheetFits(page, 'Código de rastreio do fornecedor', ['Salvar', 'Cancelar'])
    await sheet.getByLabel('Transportadora').selectOption('correios')
    await sheet.getByLabel('Código de rastreio').fill('BB987654321BR')
    await sheet.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Código salvo.')).toBeVisible()
    expect(mock.supplierCodes.at(-1)).toMatchObject({ tracking: { carrier: 'correios', trackingCode: 'BB987654321BR' } })

    await expectThumbSized(48, page.getByRole('button', { name: 'Copiar código' }), page.getByRole('button', { name: 'Alterar código' }), page.getByRole('button', { name: 'Remover código' }))
    await page.getByRole('button', { name: 'Remover código' }).click()
    await expect(page.getByText('Código removido.')).toBeVisible()
    expect(mock.supplierCodes.at(-1)).not.toHaveProperty('tracking')
  })

  test('"Enviadas" shows the code under the supplier as a card that fits', async ({ page }) => {
    await mockPedidosEnvio(page, { supplierTracking: true })
    await page.goto('/compras?tab=enviadas')

    await expect(page.getByText('Correios: AA123456789BR')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(44, page.getByRole('button', { name: 'Copiar código' }))
  })
})
