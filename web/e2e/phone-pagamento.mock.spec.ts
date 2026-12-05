import { expect, test } from '@playwright/test'

import { mockPagamento, orderIds } from './pagamento-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// "Desvincular conta do Asaas" (ADR 0047) at phone size (ADR 0029), in the `phone`
// project of playwright.config.ts: 390 x 844, touch. Like pagamento.mock.spec.ts
// it runs against `vite preview` with the API mocked (e2e/pagamento-mock.ts).
// Both dialogs are full-screen sheets whose buttons stay in reach, a thumb can
// hit every control, and nothing scrolls sideways.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Desvincular conta do Asaas at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the confirmation is a sheet with its buttons in reach, and unlinking brings back "Receber pelo Asaas"', async ({ page }) => {
    const mock = await mockPagamento(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Configurações', exact: true }).click()

    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    const open = pagamento.getByRole('button', { name: 'Desvincular conta do Asaas' })
    await open.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, open)
    await open.click()

    const sheet = await expectSheetFits(page, 'Desvincular a conta do Asaas?', ['Desvincular', 'Voltar'])
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Desvincular', exact: true }), sheet.getByRole('button', { name: 'Voltar', exact: true }))
    await sheet.getByRole('button', { name: 'Desvincular', exact: true }).click()

    await expect(pagamento.getByRole('status').filter({ hasText: 'Conta do Asaas desvinculada.' })).toBeVisible()
    await expect(pagamento.getByRole('button', { name: 'Receber pelo Asaas' })).toBeVisible()
    await expectNoSideScroll(page)
    expect(mock.unlinks).toBe(1)
  })

  test('the refusal is a sheet: the list, the order links a thumb can hit, and "Entendi" in reach', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.refusal = {
      openItems: [
        { kind: 'open_charges', count: 1 },
        { kind: 'pending_payments', count: 2 },
        { kind: 'to_refund', count: 1 },
        { kind: 'contested', count: 1 },
        { kind: 'refunds_in_progress', count: 1 },
        { kind: 'awaiting_checkout', count: 2 },
        { kind: 'webhook_events', count: 1 },
      ],
      references: [
        { id: orderIds['P-0231'], name: 'P-0231' },
        { id: orderIds['P-0230'], name: 'P-0230' },
      ],
    }
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    await pagamento.getByRole('button', { name: 'Desvincular conta do Asaas' }).click()
    await page.getByRole('dialog', { name: 'Desvincular a conta do Asaas?' }).getByRole('button', { name: 'Desvincular', exact: true }).click()

    const sheet = await expectSheetFits(page, 'Desvincular conta do Asaas', ['Entendi'])
    await expect(sheet.getByText('2 pagamentos em andamento (Pix gerado ou cartão em análise)')).toBeVisible()
    await expect(sheet.getByText('1 devolução em andamento no Asaas')).toBeVisible()
    await expect(sheet.getByRole('link', { name: 'P-0231' })).toBeVisible()
    await expectThumbSized(44, sheet.getByRole('link', { name: 'P-0231' }), sheet.getByRole('link', { name: 'P-0230' }))
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Entendi', exact: true }))

    await sheet.getByRole('button', { name: 'Entendi', exact: true }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(pagamento.getByText('Conta no Asaas')).toBeVisible()
  })
})
