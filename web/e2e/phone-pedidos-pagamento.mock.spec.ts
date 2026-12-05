import { expect, type Page, test } from '@playwright/test'

import { mockPedidosPagamento, orderUrl } from './pedidos-pagamento-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized } from './support'

// "Pagar ao fazer o pedido" in the admin at phone size (ADR 0029), in the `phone`
// project of playwright.config.ts: 390 x 844, touch. Like
// pedidos-pagamento.mock.spec.ts it runs against `vite preview` with the API
// mocked (e2e/pedidos-pagamento-mock.ts). Nothing may scroll sideways, every
// control a thumb hits is 48 px tall, and the dialogs are full-screen sheets.
/** defaultsForm is the form of Prazos e sinal: other sections of Configurações have a "Salvar" of their own. */
const defaultsForm = (page: Page) => page.locator('form', { hasText: 'Prazos e sinal' })

const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Pagar ao fazer o pedido in the admin at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Configurações: the switch, its hints and the suggestion fit, with 48 px controls', async ({ page }) => {
    await mockPedidosPagamento(page, { available: true, stored: false, suggested: true, asksDeposit: false })
    await page.goto('/configuracoes')

    const option = page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })
    await expect(option).toBeVisible()
    await expect(page.getByText('Vale para pedidos da página da loja.')).toBeVisible()
    const suggestion = page.getByRole('group', { name: 'Sugestão: pagar ao fazer o pedido' }).first()
    await expect(suggestion).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, option, suggestion.getByRole('button', { name: 'Ligar' }), suggestion.getByRole('button', { name: 'Agora não' }))
  })

  test('Configurações: turning "Pedir sinal" off asks in a sheet whose buttons stay in reach', async ({ page }) => {
    const mock = await mockPedidosPagamento(page, { available: true, stored: false })
    await page.goto('/configuracoes')

    await page.getByRole('switch', { name: 'Pedir sinal' }).click()
    const sheet = await expectSheetFits(page, 'Desligar o sinal?', ['Desligar', 'Voltar'])
    await expect(sheet).toContainText('só entram na fila depois que o cliente paga o pedido todo')
    await sheet.getByRole('button', { name: 'Desligar' }).click()
    await expect(page.getByRole('switch', { name: 'Pagar ao fazer o pedido' })).toBeChecked()
    await defaultsForm(page).getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Configurações salvas.')).toBeVisible()
    expect(mock.saves[0]).toMatchObject({ asksDeposit: false, paysAtCheckout: true })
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
})
