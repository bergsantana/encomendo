import { expect, type Page, test } from '@playwright/test'

import { mockPedidosPagamento, orderUrl } from './pedidos-pagamento-mock'

// "Pagar ao fazer o pedido" in the admin (ADR 0046) at desktop size, against
// `vite preview` with the API mocked (e2e/pedidos-pagamento-mock.ts, written
// from docs/api/openapi.yaml), so this spec runs in CI with no stack. The phone
// sizes are in phone-pedidos-pagamento.mock.spec.ts.
/** defaultsForm is the form of Prazos e sinal: other sections of Configurações have a "Salvar" of their own. */
const defaultsForm = (page: Page) => page.locator('form', { hasText: 'Prazos e sinal' })

const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Pagar ao fazer o pedido in the admin with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Configurações: turning "Pedir sinal" off turns the option on, and the save sends both', async ({ page }) => {
    const mock = await mockPedidosPagamento(page, { available: true, stored: false })
    await page.goto('/configuracoes')

    const option = page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })
    await expect(option).not.toBeChecked()
    await expect(page.getByText('O cliente paga o sinal pelo Asaas ao fazer o pedido na página da loja.')).toBeVisible()

    await page.getByRole('switch', { name: 'Pedir sinal' }).click()
    const dialog = page.getByRole('dialog', { name: 'Desligar o sinal?' })
    await expect(dialog).toContainText('Pedidos novos da página da loja só entram na fila depois que o cliente paga o pedido todo.')
    await dialog.getByRole('button', { name: 'Desligar' }).click()

    await expect(option).toBeChecked()
    await expect(page.getByText('O cliente paga o pedido todo pelo Asaas, com o frete, ao fazer o pedido na página da loja.')).toBeVisible()
    await defaultsForm(page).getByRole('button', { name: 'Salvar' }).click()

    await expect(page.getByText('Configurações salvas.')).toBeVisible()
    expect(mock.saves[0]).toMatchObject({ asksDeposit: false, paysAtCheckout: true })
  })

  test('Configurações: without an approved account the option is disabled, says why and is never sent', async ({ page }) => {
    const mock = await mockPedidosPagamento(page, { available: false })
    await page.goto('/configuracoes')

    const option = page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })
    await expect(option).toBeDisabled()
    await expect(page.getByText('Disponível com a conta do Asaas aprovada.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Ir para Pagamento' })).toBeVisible()
    await defaultsForm(page).getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Configurações salvas.')).toBeVisible()
    expect(mock.saves[0]).not.toHaveProperty('paysAtCheckout')
  })

  test('Configurações: the suggestion, and "Agora não" ends it', async ({ page }) => {
    const mock = await mockPedidosPagamento(page, { available: true, stored: false, suggested: true, asksDeposit: false })
    await page.goto('/configuracoes')

    const suggestion = page.getByRole('group', { name: 'Sugestão: pagar ao fazer o pedido' }).first()
    await expect(suggestion).toContainText('Sua loja não pede sinal. Quer que o cliente pague ao fazer o pedido?')
    await suggestion.getByRole('button', { name: 'Agora não' }).click()

    await expect(page.getByRole('group', { name: 'Sugestão: pagar ao fazer o pedido' })).toHaveCount(0)
    expect(mock.saves[0]).toMatchObject({ paysAtCheckout: false })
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
    await expect(dialog).toContainText('O pedido entra na fila agora, e o cliente paga depois, direto com a loja.')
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
