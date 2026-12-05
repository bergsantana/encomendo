import { expect, test } from '@playwright/test'

import { mockPagamento, orderIds } from './pagamento-mock'

// Configurações › Pagamento at desktop size: the anticipation's cost note and
// "Taxa de antecipação" (ADR 0048) and "Desvincular conta do Asaas" (ADR 0047), against `vite preview` with the API mocked (e2e/pagamento-mock.ts,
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
    await expect(dialog).toContainText('A página da loja continua no ar, mas deixa de receber pedidos.')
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

test.describe('Antecipação automática do cartão with the API mocked (ADR 0048)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the cost note says the rates, the worked examples and "(estimado)" when the table priced them', async ({ page }) => {
    await mockPagamento(page)
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })

    await expect(pagamento).toContainText('Receber antes tem custo. O Asaas cobra por mês antecipado: 2,00% ao mês no cartão à vista e 2,49% ao mês no parcelado (estimado).')
    await expect(pagamento).toContainText(/Exemplo: R\$\s1\.000,00 à vista: cerca de R\$\s20,00\. R\$\s1\.000,00 em 3x: cerca de R\$\s49,80\./)
    await expect(pagamento).toContainText('O Asaas conta os dias até cada parcela cair, então o valor real pode ser um pouco diferente.')
    await expect(pagamento.getByRole('status').filter({ hasText: 'O Asaas informou' })).toHaveCount(0)
  })

  test('the rates are the account\'s own once Asaas gives both, with no "(estimado)"', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.estimate = { source: 'asaas', suspect: false }
    await page.goto('/configuracoes')

    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    await expect(pagamento).toContainText('1,89% ao mês no cartão à vista e 1,99% ao mês no parcelado.')
    await expect(pagamento).not.toContainText('(estimado)')
  })

  test('a suspect rate warns with the rate Asaas reported', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.estimate = { source: 'table', suspect: true, suspectBasisPoints: 650 }
    await page.goto('/configuracoes')

    await expect(page.getByRole('region', { name: 'Pagamento' }).getByRole('status').filter({ hasText: 'O Asaas informou' })).toContainText('O Asaas informou 6,50% ao mês para a antecipação, acima do esperado. Até conferirmos, o Encomendo usa a tabela padrão (estimado).')
  })

  test('"Taxa de antecipação" waits for the switch, then saves at once with an Idempotency-Key', async ({ page }) => {
    const mock = await mockPagamento(page)
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    const client = pagamento.getByRole('radio', { name: 'O cliente paga (entra no Acréscimo do cartão)' })

    await expect(client).toBeDisabled()
    await expect(pagamento.getByText('Ligue a antecipação para escolher.')).toBeVisible()

    await pagamento.getByRole('switch', { name: 'Antecipar o cartão automaticamente' }).click()
    await expect(pagamento.getByRole('status').filter({ hasText: 'Antecipação ligada.' })).toBeVisible()
    await expect(client).toBeEnabled()
    await expect(pagamento).toContainText('Vale só para o cartão. Quando o cliente paga, a antecipação entra no Acréscimo do cartão')

    // The radio moves when the saved account says so, so it is clicked, not `check`ed.
    await client.click()
    await expect(pagamento.getByRole('status').filter({ hasText: 'Taxa de antecipação: o cliente paga.' })).toBeVisible()
    await expect(client).toBeChecked()
    expect(mock.payerCalls).toHaveLength(1)
    expect(mock.payerCalls[0]?.body).toEqual({ payer: 'client' })
    expect(mock.payerCalls[0]?.key).toMatch(/^[0-9a-f-]{36}$/)
  })

  test('the Taxa do Encomendo is written with the store\'s own rate, in the hint', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.feeBasisPoints = 250
    await page.goto('/configuracoes')

    await expect(page.getByRole('region', { name: 'Pagamento' })).toContainText('2,5% de cada pagamento online, já descontado no Asaas.')
  })

  test('until the account is approved the page stays up and takes no orders, and no anticipation shows', async ({ page }) => {
    await mockPagamento(page, 'under_review')
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })

    await expect(pagamento).toContainText('Até a conta ser aprovada, a página da loja fica no ar, mas não recebe pedidos.')
    await expect(pagamento).not.toContainText('Antecipação automática do cartão')
  })

  test('the refusal of "Desvincular" counts the store orders with a saldo, and says how to close them', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.refusal = { openItems: [{ kind: 'store_balances', count: 2 }], references: [{ id: orderIds['P-0231'], name: 'P-0231' }] }
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })

    await pagamento.getByRole('button', { name: 'Desvincular conta do Asaas' }).click()
    await page.getByRole('dialog', { name: 'Desvincular a conta do Asaas?' }).getByRole('button', { name: 'Desvincular', exact: true }).click()

    const refusal = page.getByRole('dialog', { name: 'Desvincular conta do Asaas' })
    await expect(refusal.getByText('2 pedidos da loja com saldo a receber')).toBeVisible()
    await expect(refusal).toContainText('Pedidos da loja com saldo a receber: cobre o saldo pelo Asaas ou cancele o pedido.')
  })
})
