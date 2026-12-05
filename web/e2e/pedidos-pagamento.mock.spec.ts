import { expect, type Page, test } from '@playwright/test'

import { mockPedidosPagamento, orderUrl } from './pedidos-pagamento-mock'

// The store page order in the admin (ADR 0046, ADR 0048) at desktop size, against
// `vite preview` with the API mocked (e2e/pedidos-pagamento-mock.ts, written
// from docs/api/openapi.yaml), so this spec runs in CI with no stack. The phone
// sizes are in phone-pedidos-pagamento.mock.spec.ts.
/** defaultsForm is the form of Prazos e sinal: other sections of Configurações have a "Salvar" of their own. */
const defaultsForm = (page: Page) => page.locator('form', { hasText: 'Prazos e sinal' })

const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('The store page order in the admin with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Configurações: no "Pagar ao fazer o pedido" switch and no suggestion, one static line under "Pedir sinal"', async ({ page }) => {
    await mockPedidosPagamento(page, { asksDeposit: false })
    await page.goto('/configuracoes')

    await expect(page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })).toHaveCount(0)
    await expect(page.getByRole('group', { name: 'Sugestão: pagar ao fazer o pedido' })).toHaveCount(0)
    await expect(page.getByText('Sua loja não pede sinal.')).toHaveCount(0)
    await expect(page.getByText('Na página da loja, o cliente paga ao fazer o pedido, pelo Asaas. Sem o pagamento em 24 horas, o pedido é cancelado sozinho. Até ser pago, o pedido não aparece em Hoje, Compras nem Produção.')).toBeVisible()
  })

  test('Configurações: turning "Pedir sinal" off asks with the one text, and the save sends no paysAtCheckout', async ({ page }) => {
    const mock = await mockPedidosPagamento(page)
    await page.goto('/configuracoes')

    await page.getByRole('switch', { name: 'Pedir sinal' }).click()
    const dialog = page.getByRole('dialog', { name: 'Desligar o sinal?' })
    await expect(dialog).toContainText('Na página da loja, o cliente passa a pagar o pedido todo ao fazer o pedido. Pedidos feitos pela equipe são confirmados ao serem feitos, e as compras e a produção começam na hora. Pedidos já feitos continuam pedindo o sinal.')
    await dialog.getByRole('button', { name: 'Desligar' }).click()
    await defaultsForm(page).getByRole('button', { name: 'Salvar' }).click()

    await expect(page.getByText('Configurações salvas.')).toBeVisible()
    expect(mock.saves[0]).toMatchObject({ asksDeposit: false })
    expect(mock.saves[0]).not.toHaveProperty('paysAtCheckout')
  })

  test('Pedidos: unpaid orders are out of the list, and the chip "Aguardando pagamento" brings them', async ({ page }) => {
    const mock = await mockPedidosPagamento(page, { role: 'staff' })
    await page.goto('/pedidos')

    await expect(page.getByRole('link', { name: 'P-0230' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'P-0231' })).toHaveCount(0)

    await page.getByRole('button', { name: 'Aguardando pagamento' }).click()
    const row = page.getByRole('row', { name: /P-0231/ })
    await expect(row).toContainText('Aguardando pagamento')
    await expect(row).not.toContainText('Aguardando sinal')
    await expect(page.getByText('Pedidos da loja que o cliente ainda não pagou.')).toBeVisible()
    await expect(page).toHaveURL(/scope=awaiting_payment/)
    expect(mock.lists.at(-1)).toBe('awaiting_payment')
  })

  test('the order screen: the word, the banner with the deadline, and the Dono releases it', async ({ page }) => {
    const mock = await mockPedidosPagamento(page)
    await page.goto(orderUrl)

    await expect(page.getByRole('heading', { name: 'Pedido P-0231' })).toBeVisible()
    const banner = page.getByRole('region', { name: 'Aguardando pagamento' })
    await expect(banner).toContainText('Aguardando pagamento do cliente. O pedido entra na fila quando for pago, e é cancelado sozinho em domingo, 15:30.')
    await expect(page.getByText('Aguardando sinal')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Registrar pagamento' })).toHaveCount(0)

    await banner.getByRole('button', { name: 'Liberar sem o pagamento' }).click()
    const dialog = page.getByRole('dialog', { name: 'Liberar sem o pagamento?' })
    await expect(dialog).toContainText('O pedido entra na fila agora, e o cliente paga depois pelo link do pedido, por Pix ou cartão.')
    await dialog.getByRole('button', { name: 'Liberar' }).click()

    await expect(page.getByRole('region', { name: 'Aguardando pagamento' })).toHaveCount(0)
    await expect(page.getByText('Liberado sem o pagamento')).toBeVisible()
    expect(mock.releases).toHaveLength(1)
  })

  test('the order screen of an Admin has no release, only the menu', async ({ page }) => {
    await mockPedidosPagamento(page, { role: 'admin' })
    await page.goto(orderUrl)

    await expect(page.getByRole('region', { name: 'Aguardando pagamento' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Liberar sem o pagamento' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Mais ações' }).click()
    await expect(page.getByRole('button', { name: 'Cancelar pedido' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Enviar link de acompanhamento' })).toBeVisible()
  })
})

test.describe('Pagamentos of a store page order with the API mocked (ADR 0048)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  const pagamentos = (page: Page) => page.getByRole('region', { name: 'Pagamentos' })

  test('there is no "Registrar pagamento": the sentence says it is paid only by Asaas, and "Cobrar pelo Asaas" stays', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true })
    await page.goto(orderUrl)

    await expect(pagamentos(page).getByText('Pedido da página da loja: pago só pelo Asaas. Para o saldo, use Cobrar pelo Asaas.')).toBeVisible()
    await expect(pagamentos(page).getByRole('button', { name: 'Registrar pagamento' })).toHaveCount(0)
    await expect(pagamentos(page).getByRole('button', { name: 'Cobrar pelo Asaas' })).toBeEnabled()
  })

  test('without an approved account it says charging is not possible, and the Dono is sent to Pagamento', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, account: 'under_review' })
    await page.goto(orderUrl)

    await expect(pagamentos(page)).toContainText('Pedido da página da loja: pago só pelo Asaas. Não é possível cobrar enquanto a conta do Asaas da loja não estiver aprovada.')
    await expect(pagamentos(page).getByRole('link', { name: 'Ir para Pagamento' })).toHaveAttribute('href', '/configuracoes#pagamento')
    await expect(pagamentos(page).getByRole('button', { name: 'Cobrar pelo Asaas' })).toHaveCount(0)
  })

  test('the Admin reads the same sentence with no link, since Pagamento is the Dono\'s', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, account: 'under_review', role: 'admin' })
    await page.goto(orderUrl)

    await expect(pagamentos(page)).toContainText('Não é possível cobrar enquanto a conta do Asaas da loja não estiver aprovada.')
    await expect(pagamentos(page).getByRole('link', { name: 'Ir para Pagamento' })).toHaveCount(0)
  })

  test('a saldo under the online minimum turns "Cobrar pelo Asaas" off and says how to close the order', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, balanceCents: 300 })
    await page.goto(orderUrl)

    await expect(pagamentos(page).getByRole('button', { name: 'Cobrar pelo Asaas' })).toBeDisabled()
    await expect(pagamentos(page)).toContainText(/O saldo de R\$\s3,00 fica abaixo do mínimo para pagamento online \(R\$\s5,00\)\./)
    await expect(pagamentos(page)).toContainText('Para fechar o pedido, dê esse valor como desconto em Alterar pedido.')
  })

  test('a card payment shows its anticipation to the Dono only, with "(estimado)" and no word on who paid it', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, cardPayment: true })
    await page.goto(orderUrl)

    await expect(pagamentos(page).getByRole('table', { name: 'Pagamentos do pedido' })).toContainText(/Antecipação: cerca de R\$\s49,80 \(estimado\)/)
    await expect(pagamentos(page)).not.toContainText('paga pelo cliente')
  })

  test('the Admin sees the card payment with no anticipation line', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, cardPayment: true, role: 'admin' })
    await page.goto(orderUrl)

    await expect(pagamentos(page).getByRole('table', { name: 'Pagamentos do pedido' })).toBeVisible()
    await expect(pagamentos(page)).not.toContainText('Antecipação')
  })
})
