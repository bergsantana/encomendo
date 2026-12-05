import { expect, type Page, test } from '@playwright/test'

import { mockPedidosPagamento, orderUrl } from './pedidos-pagamento-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// The store page order in the admin at phone size (ADR 0029, ADR 0046, ADR 0048), in the `phone`
// project of playwright.config.ts: 390 x 844, touch. Like
// pedidos-pagamento.mock.spec.ts it runs against `vite preview` with the API
// mocked (e2e/pedidos-pagamento-mock.ts). Nothing may scroll sideways, every
// control a thumb hits is 48 px tall, and the dialogs are full-screen sheets.
/** defaultsForm is the form of Prazos e sinal: other sections of Configurações have a "Salvar" of their own. */
const defaultsForm = (page: Page) => page.locator('form', { hasText: 'Prazos e sinal' })

const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('The store page order in the admin at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Configurações: the static line fits, with no switch and no suggestion', async ({ page }) => {
    await mockPedidosPagamento(page, { asksDeposit: false })
    await page.goto('/configuracoes')

    await expect(page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })).toHaveCount(0)
    await expect(page.getByRole('group', { name: 'Sugestão: pagar ao fazer o pedido' })).toHaveCount(0)
    await expect(page.getByText('Na página da loja, o cliente paga ao fazer o pedido, pelo Asaas.')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('Configurações: turning "Pedir sinal" off asks in a sheet whose buttons stay in reach', async ({ page }) => {
    const mock = await mockPedidosPagamento(page)
    await page.goto('/configuracoes')

    await page.getByRole('switch', { name: 'Pedir sinal' }).click()
    const sheet = await expectSheetFits(page, 'Desligar o sinal?', ['Desligar', 'Voltar'])
    await expect(sheet).toContainText('o cliente passa a pagar o pedido todo ao fazer o pedido')
    await sheet.getByRole('button', { name: 'Desligar' }).click()
    await defaultsForm(page).getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Configurações salvas.')).toBeVisible()
    expect(mock.saves[0]).toMatchObject({ asksDeposit: false })
    expect(mock.saves[0]).not.toHaveProperty('paysAtCheckout')
  })

  test('Pedidos: the chip brings the unpaid orders as a card with the word in place of the status', async ({ page }) => {
    await mockPedidosPagamento(page, { role: 'staff' })
    await page.goto('/pedidos')

    const chip = page.getByRole('button', { name: 'Aguardando pagamento' })
    await expectThumbSized(48, chip)
    await chip.click()
    await expect(page.getByRole('row', { name: /P-0231/ })).toContainText('Aguardando pagamento')
    await expectNoSideScroll(page)
  })

  test('the order screen: banner, release sheet and no side scroll', async ({ page }) => {
    const mock = await mockPedidosPagamento(page)
    await page.goto(orderUrl)

    const banner = page.getByRole('region', { name: 'Aguardando pagamento' })
    await expect(banner).toContainText('cancelado sozinho em domingo, 15:30')
    await expectNoSideScroll(page)
    await expectThumbSized(48, banner.getByRole('button', { name: 'Liberar sem o pagamento' }))
    await banner.getByRole('button', { name: 'Liberar sem o pagamento' }).click()
    const sheet = await expectSheetFits(page, 'Liberar sem o pagamento?', ['Liberar', 'Voltar'])
    await sheet.getByRole('button', { name: 'Liberar' }).click()
    await expect(page.getByText('Liberado sem o pagamento')).toBeVisible()
    expect(mock.releases).toHaveLength(1)
    await expectNoSideScroll(page)
  })

  test('the Pagamentos block of a store page order: sentence, "Cobrar pelo Asaas" a thumb can hit, nothing sideways', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, cardPayment: true })
    await page.goto(orderUrl)

    const pagamentos = page.getByRole('region', { name: 'Pagamentos' })
    await expect(pagamentos.getByText('Pedido da página da loja: pago só pelo Asaas. Para o saldo, use Cobrar pelo Asaas.')).toBeVisible()
    await expect(pagamentos.getByRole('button', { name: 'Registrar pagamento' })).toHaveCount(0)
    await expect(pagamentos).toContainText(/Antecipação: cerca de R\$\s49,80 \(estimado\)/)
    await expectThumbSized(48, pagamentos.getByRole('button', { name: 'Cobrar pelo Asaas' }))
    await expectNoSideScroll(page)
  })

  test('a saldo under the minimum and a store with no approved account read in full on a phone', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, balanceCents: 300 })
    await page.goto(orderUrl)
    const pagamentos = page.getByRole('region', { name: 'Pagamentos' })

    await expect(pagamentos.getByRole('button', { name: 'Cobrar pelo Asaas' })).toBeDisabled()
    await expect(pagamentos).toContainText('Para fechar o pedido, dê esse valor como desconto em Alterar pedido.')
    await expectNoSideScroll(page)
  })

  test('without an approved account the sentence and "Ir para Pagamento" fit', async ({ page }) => {
    await mockPedidosPagamento(page, { flow: true, account: 'under_review' })
    await page.goto(orderUrl)

    const link = page.getByRole('region', { name: 'Pagamentos' }).getByRole('link', { name: 'Ir para Pagamento' })
    await expect(link).toBeVisible()
    await expectThumbSized(48, link)
    await expectNoSideScroll(page)
  })
})
