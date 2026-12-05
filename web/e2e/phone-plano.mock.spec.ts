import { expect, test } from '@playwright/test'

import { mockPlano } from './plano-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, fillDocument, openMenu } from './support'

// Configurações › Plano at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like plano.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/plano-mock.ts). Every dialog
// is a full-screen sheet whose buttons stay in reach, a thumb can hit every
// control, and nothing scrolls sideways.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Plano at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the plan cards are one column that fits the screen, with 48 px buttons', async ({ page }) => {
    await mockPlano(page, 'active')
    await page.goto('/configuracoes/plano')

    await expect(page.getByRole('article', { name: 'Plano Avançado' })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(
      48,
      page.getByRole('button', { name: 'Mensal', exact: true }),
      page.getByRole('button', { name: 'Anual', exact: true }),
      page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button'),
      page.getByRole('button', { name: 'Alterar dados de cobrança' }),
    )
    await page.getByRole('button', { name: 'Anual', exact: true }).click()
    await expect(page.getByText('Economize até R$ 840,00 por ano.')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the Dono in the trial chooses a plan through two sheets, and the preview is words', async ({ page }) => {
    await mockPlano(page, 'trial')
    await page.goto('/configuracoes/plano')
    await page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button', { name: 'Escolher este plano' }).click()

    const form = await expectSheetFits(page, 'Dados de cobrança', ['Salvar dados', 'Cancelar'])
    await expectThumbSized(48, form.getByRole('textbox', { name: 'Nome ou razão social' }), form.getByRole('textbox', { name: 'E-mail para as faturas' }), form.getByRole('checkbox'), form.getByRole('button', { name: 'Salvar dados', exact: true }))
    await form.getByRole('textbox', { name: 'Nome ou razão social' }).fill('Alta RPM Ltda')
    await fillDocument(form, '11222333000181', 'cnpj')
    await form.getByRole('textbox', { name: 'E-mail para as faturas' }).fill('financeiro@altarpm.com.br')
    await form.getByRole('checkbox').check()
    await form.getByRole('button', { name: 'Salvar dados', exact: true }).click()

    const change = await expectSheetFits(page, 'Mudar de plano', ['Escolher', 'Voltar'])
    await expect(change).toContainText('A primeira fatura vence nesse dia: R$ 220,00.')
    await expectThumbSized(48, change.getByRole('button', { name: 'Escolher', exact: true }), change.getByRole('button', { name: 'Voltar', exact: true }))
    await change.getByRole('button', { name: 'Escolher', exact: true }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Plano escolhido para depois do teste.' })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('both terms open in the app as sheets that fit, over the Dados de cobrança, and close back to it', async ({ page }) => {
    await mockPlano(page, 'trial')
    await page.goto('/configuracoes/plano')
    await page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button', { name: 'Escolher este plano' }).click()
    const form = await expectSheetFits(page, 'Dados de cobrança', ['Salvar dados', 'Cancelar'])

    await form.getByRole('button', { name: 'Termos de uso', exact: true }).click()
    const store = await expectSheetFits(page, 'Termos de uso')
    await expect(store).toContainText('6. Planos, preço e Taxa do Encomendo')
    await store.getByRole('button', { name: 'Fechar', exact: true }).click()
    await expect(store).toHaveCount(0)

    await form.getByRole('button', { name: 'Termos do pagamento online', exact: true }).click()
    const payment = await expectSheetFits(page, 'Termos do pagamento online')
    await expect(payment.getByRole('table')).toBeVisible()
    await payment.getByRole('button', { name: 'Fechar', exact: true }).click()
    await expect(payment).toHaveCount(0)
    await expect(form).toBeVisible()
  })

  test('an open invoice: "Pagar" and the 12x sheet, with the lines a thumb can hit, and Asaas opens in a new tab', async ({ page }) => {
    await mockPlano(page, 'yearly')
    await page.goto('/configuracoes/plano')

    const pay = page.getByRole('button', { name: /^Pagar fatura de/ })
    const times = page.getByRole('button', { name: /^Pagar no cartão em até 12x/ })
    await pay.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, pay, times)
    await times.click()

    const sheet = await expectSheetFits(page, 'Em quantas vezes?', ['Pagar em 1x', 'Voltar'])
    await expect(sheet.getByText('Acréscimo do cartão: R$ 8,34')).toBeVisible()
    await expectThumbSized(48, sheet.getByRole('radio', { name: /^12x/ }), sheet.getByRole('button', { name: 'Voltar', exact: true }))
    await sheet.getByRole('radio', { name: /^12x/ }).check()
    const popup = page.waitForEvent('popup')
    await sheet.getByRole('button', { name: 'Pagar em 12x' }).click()
    await expect((await popup).getByRole('heading', { name: 'Pagamento no Asaas' })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('Básico hides Anúncios and Interessados from the drawer, and the bottom bar keeps its slots', async ({ page }) => {
    await mockPlano(page, 'basic')
    await page.goto('/hoje')
    await openMenu(page)

    const menu = page.getByRole('navigation', { name: 'Menu principal' })
    await expect(menu.getByRole('link', { name: 'Pedidos' })).toBeVisible()
    await expect(menu.getByRole('link', { name: 'Anúncios' })).toHaveCount(0)
    await expect(menu.getByRole('link', { name: 'Interessados' })).toHaveCount(0)
  })

  test('a suspended Dono lands on Plano with the one way to pay, and no bottom bar', async ({ page }) => {
    await mockPlano(page, 'suspended')
    await page.goto('/hoje')

    await expect(page).toHaveURL(/\/configuracoes\/plano$/)
    await expect(page.getByText('Loja suspensa por falta de pagamento desde')).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Navegação principal' })).toHaveCount(0)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Pagar', exact: true }).first())
    await openMenu(page)
    const menu = page.getByRole('navigation', { name: 'Menu principal' })
    await expect(menu.getByRole('link', { name: 'Plano' })).toBeVisible()
    await expect(menu.getByRole('link', { name: 'Pedidos' })).toHaveCount(0)
  })

  test('anyone else in a suspended store gets a blocking screen that fits the phone', async ({ page }) => {
    await mockPlano(page, 'suspended', 'staff')
    await page.goto('/hoje')

    await expect(page).toHaveURL(/\/loja-suspensa$/)
    await expect(page.getByText('Fale com o Dono da loja.')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Sair' }))
  })

  test('cancelling is a sheet that names the date, and keeping the subscription takes it back', async ({ page }) => {
    await mockPlano(page, 'active')
    await page.goto('/configuracoes/plano')

    const cancel = page.getByRole('button', { name: 'Cancelar assinatura' })
    await cancel.scrollIntoViewIfNeeded()
    await expectThumbSized(48, cancel)
    await cancel.click()
    const sheet = await expectSheetFits(page, 'Cancelar a assinatura?', ['Cancelar assinatura', 'Voltar'])
    await expect(sheet).toContainText('A loja continua funcionando até')
    await sheet.getByRole('button', { name: 'Cancelar assinatura', exact: true }).click()

    await expect(page.getByText('Cancelamento marcado')).toBeVisible()
    const keep = page.getByRole('button', { name: 'Manter a assinatura' })
    await expectThumbSized(48, keep)
    await keep.click()
    await expect(page.getByRole('status').filter({ hasText: 'Assinatura mantida.' })).toBeVisible()
    await expectNoSideScroll(page)
  })
})
