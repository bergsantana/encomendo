import { expect, test } from '@playwright/test'

import { mockPagamento, orderIds } from './pagamento-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// The anticipation's cost note and "Taxa de antecipação" (ADR 0048) and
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

test.describe('Antecipação automática do cartão at phone size, with the API mocked (ADR 0048)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the cost note and the payer fit, the radios are 48 px, and the choice saves', async ({ page }) => {
    const mock = await mockPagamento(page)
    await page.goto('/configuracoes')
    const pagamento = page.getByRole('region', { name: 'Pagamento' })
    const switchInput = pagamento.getByRole('switch', { name: 'Antecipar o cartão automaticamente' })
    await switchInput.scrollIntoViewIfNeeded()

    await expect(pagamento).toContainText('Receber antes tem custo.')
    await expect(pagamento).toContainText(/cerca de R\$\s49,80/)
    await expect(pagamento.getByText('Ligue a antecipação para escolher.')).toBeVisible()
    await expectNoSideScroll(page)

    await expectThumbSized(48, switchInput)
    await switchInput.click()
    await expect(pagamento.getByRole('status').filter({ hasText: 'Antecipação ligada.' })).toBeVisible()
    const store = pagamento.getByRole('radio', { name: 'A loja paga', exact: true })
    const client = pagamento.getByRole('radio', { name: 'O cliente paga (entra no Acréscimo do cartão)' })
    await expectThumbSized(48, store, client)
    // The radio moves when the saved account says so, so it is clicked, not `check`ed.
    await client.click()
    await expect(pagamento.getByRole('status').filter({ hasText: 'Taxa de antecipação: o cliente paga.' })).toBeVisible()
    await expectNoSideScroll(page)
    expect(mock.payerCalls.map((call) => call.body)).toEqual([{ payer: 'client' }])
  })

  test('a suspect rate warning wraps inside the screen', async ({ page }) => {
    const mock = await mockPagamento(page)
    mock.estimate = { source: 'table', suspect: true, suspectBasisPoints: 650 }
    await page.goto('/configuracoes')

    const warning = page.getByRole('region', { name: 'Pagamento' }).getByRole('status').filter({ hasText: 'O Asaas informou' })
    await warning.scrollIntoViewIfNeeded()
    await expect(warning).toContainText('O Asaas informou 6,50% ao mês')
    await expectNoSideScroll(page)
  })
})
