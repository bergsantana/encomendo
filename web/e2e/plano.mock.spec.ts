import { expect, type Page, test } from '@playwright/test'

import { type Mock, mockPlano } from './plano-mock'
import { fillDocument } from './support'

// Configurações › Plano at desktop size (ADR 0049): choose a plan, the preview,
// paying on Asaas's page, Básico without the menus, a suspended store, cancel
// and keep. It runs against `vite preview` with the API mocked
// (e2e/plano-mock.ts, written from docs/api/openapi.yaml), so it needs no
// stack. The phone sizes are in phone-plano.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const menu = (page: Page) => page.getByRole('navigation', { name: 'Menu principal' })

test.describe('Plano with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the Dono in the trial chooses a plan: the details first, then the preview, then it is for after the trial', async ({ page }) => {
    const mock: Mock = await mockPlano(page, 'trial')
    await page.goto('/configuracoes/plano')

    await expect(page.getByRole('heading', { name: 'Plano', level: 1 })).toBeVisible()
    await expect(page.getByText('Depois do teste: Básico mensal, R$ 50,00 por mês e taxa de 1% por venda online.')).toBeVisible()
    await page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button', { name: 'Escolher este plano' }).click()

    const form = page.getByRole('dialog', { name: 'Dados de cobrança' })
    await form.getByRole('textbox', { name: 'Nome ou razão social' }).fill('Alta RPM Ltda')
    await fillDocument(form, '11222333000181', 'cnpj')
    await form.getByRole('textbox', { name: 'E-mail para as faturas' }).fill('financeiro@altarpm.com.br')
    await form.getByRole('checkbox').check()
    await form.getByRole('button', { name: 'Salvar dados' }).click()

    const change = page.getByRole('dialog', { name: 'Mudar de plano' })
    await expect(change).toContainText('Durante o teste, o plano escolhido começa quando o teste acabar')
    await expect(change).toContainText('A primeira fatura vence nesse dia: R$ 220,00.')
    await change.getByRole('button', { name: 'Escolher', exact: true }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Plano escolhido para depois do teste.' })).toBeVisible()
    await expect(page.getByText('Depois do teste: Avançado mensal, R$ 220,00; a primeira fatura vence em')).toBeVisible()
    expect(mock.to('PUT', '/billing/details')[0]?.body).toMatchObject({ document: { kind: 'cnpj', value: '11222333000181' }, acceptedTerms: true })
    expect(mock.to('PUT', '/billing/plan')[0]?.key).toBeTruthy()

    await page.getByRole('button', { name: 'Manter o plano atual' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Mudança de plano desfeita.' })).toBeVisible()
    await expect(page.getByText('Depois do teste: Básico mensal, R$ 50,00 por mês')).toBeVisible()
  })

  test('an upgrade shows today\'s charge from the backend before it is confirmed', async ({ page }) => {
    const mock = await mockPlano(page, 'active')
    await page.goto('/configuracoes/plano')

    await page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button', { name: 'Escolher este plano' }).click()

    const change = page.getByRole('dialog', { name: 'Mudar de plano' })
    await expect(change).toContainText('Mudar para Avançado agora. Você paga hoje R$ 30,00')
    await expect(change).toContainText('A taxa por venda passa a 0,25% agora.')
    await change.getByRole('button', { name: 'Mudar agora' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Plano alterado para Avançado.' })).toBeVisible()
    expect(mock.to('PUT', '/billing/plan')).toHaveLength(1)
  })

  test('"Pagar" opens Asaas\'s page in a new tab and says what to expect', async ({ page }) => {
    const mock = await mockPlano(page, 'past_due')
    await page.goto('/configuracoes/plano')
    await expect(page.getByText('Fatura vencida em')).toBeVisible()

    const popup = page.waitForEvent('popup')
    await page.getByRole('button', { name: /^Pagar fatura de/ }).click()

    const asaas = await popup
    await expect(asaas.getByRole('heading', { name: 'Pagamento no Asaas' })).toBeVisible()
    await expect(page.getByText('Quando o Asaas confirmar o pagamento, a fatura aparece como paga.')).toBeVisible()
    expect(mock.to('POST', `/billing/invoices/${String(mock.invoices[0]?.id)}/pay`)[0]?.body).toEqual({ mode: 'any' })
  })

  test('a yearly invoice may be paid in 12x, with the Acréscimo do cartão from the backend', async ({ page }) => {
    const mock = await mockPlano(page, 'yearly')
    await page.goto('/configuracoes/plano')

    await page.getByRole('button', { name: /^Pagar no cartão em até 12x/ }).click()
    const times = page.getByRole('dialog', { name: 'Em quantas vezes?' })
    await expect(times.getByText('12x de R$ 67,36 (total R$ 808,34)')).toBeVisible()
    await expect(times.getByText('Acréscimo do cartão: R$ 8,34')).toBeVisible()
    await times.getByRole('radio', { name: /^12x/ }).check()

    const popup = page.waitForEvent('popup')
    await times.getByRole('button', { name: 'Pagar em 12x' }).click()
    await popup

    expect(mock.calls.find((call) => call.path.endsWith('/pay'))?.body).toEqual({ mode: 'card_installments', installments: 12 })
  })

  test('Básico has no Anúncios or Interessados in the menu, and Configurações offers the plans instead', async ({ page }) => {
    await mockPlano(page, 'basic')
    await page.goto('/configuracoes')

    await expect(menu(page).getByRole('link', { name: 'Pedidos' })).toBeVisible()
    await expect(menu(page).getByRole('link', { name: 'Anúncios' })).toHaveCount(0)
    await expect(menu(page).getByRole('link', { name: 'Interessados' })).toHaveCount(0)
    const anuncios = page.getByRole('region', { name: 'Anúncios' })
    await expect(anuncios).toContainText('Anúncios, Interessados e Campanhas de WhatsApp estão nos planos Profissional e Avançado.')
    await anuncios.getByRole('button', { name: 'Ver planos' }).click()
    await expect(page).toHaveURL(/\/configuracoes\/plano$/)
  })

  test('Profissional has both entries in the menu', async ({ page }) => {
    await mockPlano(page, 'active')
    await page.goto('/hoje')

    await expect(menu(page).getByRole('link', { name: 'Anúncios' })).toBeVisible()
    await expect(menu(page).getByRole('link', { name: 'Interessados' })).toBeVisible()
  })

  test('a suspended Dono sees only Plano: any address leads there, and the menu has no other screen', async ({ page }) => {
    const mock = await mockPlano(page, 'suspended')
    await page.goto('/hoje')

    await expect(page).toHaveURL(/\/configuracoes\/plano$/)
    await expect(page.getByText(/^Loja suspensa por falta de pagamento desde \d{2}\/\d{2}\/\d{4}\./)).toBeVisible()
    await expect(menu(page).getByRole('link', { name: 'Plano' })).toBeVisible()
    await expect(menu(page).getByRole('link', { name: 'Pedidos' })).toHaveCount(0)
    await expect(menu(page).getByRole('link', { name: 'Configurações' })).toHaveCount(0)
    await page.goto('/pedidos')
    await expect(page).toHaveURL(/\/configuracoes\/plano$/)
    expect(mock.to('GET', '/orders')).toHaveLength(0)
  })

  test('a suspended Dono may choose another plan: the open invoice is issued again at it (ADR 0049 C31)', async ({ page }) => {
    const mock = await mockPlano(page, 'suspended')
    await page.goto('/configuracoes/plano')

    await expect(page.getByRole('heading', { name: 'Planos', level: 2 })).toBeVisible()
    await page.getByRole('article', { name: 'Plano Básico' }).getByRole('button', { name: 'Escolher este plano' }).click()

    const change = page.getByRole('dialog', { name: 'Mudar de plano' })
    await expect(change).toContainText('Mudar para Básico mensal agora. A fatura em aberto é cancelada e emitida de novo nesse plano: R$ 50,00, com o mesmo vencimento.')
    await expect(change).toContainText('Pague a nova fatura para reativar a loja na hora.')
    await change.getByRole('button', { name: 'Mudar agora' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'A nova fatura aparece em instantes: pague-a para reativar a loja.' })).toBeVisible()
    expect(mock.to('PUT', '/billing/plan')[0]?.body).toEqual({ plan: 'basico', cycle: 'monthly', version: 1 })
  })

  test('anyone else in a suspended store gets the blocking screen with "Trocar de loja"', async ({ page }) => {
    await mockPlano(page, 'suspended', 'staff')
    await page.goto('/hoje')

    await expect(page).toHaveURL(/\/loja-suspensa$/)
    await expect(page.getByText('Esta loja está suspensa por falta de pagamento do Encomendo. Fale com o Dono da loja.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Trocar de loja' })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toHaveCount(0)
  })

  test('cancelling names the date, then "Manter a assinatura" takes it back', async ({ page }) => {
    const mock = await mockPlano(page, 'active')
    await page.goto('/configuracoes/plano')

    await page.getByRole('button', { name: 'Cancelar assinatura' }).click()
    const confirmation = page.getByRole('dialog', { name: 'Cancelar a assinatura?' })
    await expect(confirmation).toContainText('A loja continua funcionando até')
    await expect(confirmation).toContainText('O período já pago não é devolvido.')
    await confirmation.getByRole('button', { name: 'Cancelar assinatura' }).click()

    await expect(page.getByRole('status').filter({ hasText: 'Assinatura cancelada. A loja funciona até' })).toBeVisible()
    await expect(page.getByText('Cancelamento marcado')).toBeVisible()
    await expect(page.getByRole('article', { name: 'Plano Avançado' }).getByRole('button')).toBeDisabled()
    expect(mock.to('POST', '/billing/cancel')[0]?.body).toEqual({ version: 3 })

    await page.getByRole('button', { name: 'Manter a assinatura' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Assinatura mantida.' })).toBeVisible()
    await expect(page.getByText('Cancelamento marcado')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Cancelar assinatura' })).toBeVisible()
  })
})
