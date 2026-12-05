import { expect, test } from '@playwright/test'

import { mockPagamento, orderIds } from './pagamento-mock'

// "Desvincular conta do Asaas" (ADR 0047) in Configurações › Pagamento at desktop
// size, against `vite preview` with the API mocked (e2e/pagamento-mock.ts,
// written from docs/api/openapi.yaml), so this spec runs in CI with no stack.
// The phone sizes are in phone-pagamento.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Desvincular conta do Asaas with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the Dono confirms, the account goes, and the section offers "Receber pelo Asaas" again', async ({ page }) => {
    const mock = await mockPagamento(page)
    await page.goto('/configuracoes')

    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    await expect(pagamento.getByText('A loja recebe pagamentos online.')).toBeVisible()
    await pagamento.getByRole('button', { name: 'Desvincular conta do Asaas' }).click()

    const dialog = page.getByRole('dialog', { name: 'Desvincular a conta do Asaas?' })
    await expect(dialog).toContainText('A conta continua existindo no Asaas, com o saldo da loja')
    await expect(dialog).toContainText('Para voltar a receber pelo Encomendo, é preciso criar uma conta nova no Asaas.')
    await dialog.getByRole('button', { name: 'Desvincular', exact: true }).click()

    await expect(pagamento.getByRole('status').filter({ hasText: 'Conta do Asaas desvinculada.' })).toBeVisible()
    await expect(pagamento.getByRole('button', { name: 'Receber pelo Asaas' })).toBeVisible()
    await expect(pagamento.getByText('Conta no Asaas')).toBeHidden()
    expect(mock.unlinks).toBe(1)

    await page.reload()
    await expect(pagamento.getByRole('button', { name: 'Receber pelo Asaas' })).toBeVisible()
  })

  test('"Voltar" leaves the account as it was', async ({ page }) => {
    const mock = await mockPagamento(page, 'under_review')
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })

    await pagamento.getByRole('button', { name: 'Desvincular conta do Asaas' }).click()
    await page.getByRole('dialog', { name: 'Desvincular a conta do Asaas?' }).getByRole('button', { name: 'Voltar' }).click()

    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(pagamento.getByText('O Asaas está analisando a conta.')).toBeVisible()
    expect(mock.unlinks).toBe(0)
  })

  test('what is still open refuses it: each kind with its count, and the orders as links', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.refusal = {
      openItems: [
        { kind: 'open_charges', count: 2 },
        { kind: 'pending_payments', count: 1 },
        { kind: 'awaiting_checkout', count: 1 },
        { kind: 'webhook_events', count: 3 },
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

    const refusal = page.getByRole('dialog', { name: 'Desvincular conta do Asaas' })
    await expect(refusal).toContainText('Não dá para desvincular agora. Resolva antes:')
    await expect(refusal.getByRole('listitem').filter({ hasText: '2 cobranças abertas' })).toBeVisible()
    await expect(refusal.getByText('1 pagamento em andamento (Pix gerado ou cartão em análise)')).toBeVisible()
    await expect(refusal.getByText('1 pedido aguardando pagamento')).toBeVisible()
    await expect(refusal.getByText('Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos.')).toBeVisible()
    await expect(refusal).toContainText('Pedidos:')
    await expect(refusal.getByRole('link', { name: 'P-0231' })).toHaveAttribute('href', `/pedidos/${orderIds['P-0231']}`)
    await expect(refusal).toContainText('Cancele as cobranças abertas no pedido, ou espere o cliente pagar.')

    await refusal.getByRole('button', { name: 'Entendi' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(pagamento.getByText('Conta no Asaas')).toBeVisible()
    expect(mock.exists).toBe(true)
  })
})
