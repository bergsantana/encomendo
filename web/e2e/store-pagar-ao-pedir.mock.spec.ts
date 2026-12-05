import { expect, test, type Page, type Route } from '@playwright/test'

import { ids, mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized, fillDocument, validCpf } from './support'

// "Pagar ao fazer o pedido" and the minimum order on the store page (ADR 0046),
// against `vite preview` with the API mocked (e2e/store-mock.ts, whose quote and
// order routes these specs replace: the later route wins), at desktop width and
// at 390 x 844. The real server is covered by the real-stack specs.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const money = (cents: number) => ({ cents, currency: 'BRL' })
const inHours = (hours: number): string => new Date(Date.now() + hours * 3_600_000).toISOString()

function json(route: Route, body: unknown, status = 200): Promise<void> {
  return route.fulfill({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: JSON.stringify(body) })
}

interface Line {
  itemId?: string
  quantity?: number
}

interface Checkout {
  kind: 'deposit' | 'balance'
  amount: number
}

/**
 * quoteOf prices each loose item at `unit` cents, with the minimum of R$ 5,00 and, when `checkout` is given, what "Fazer pedido e pagar"
 * asks. The numbers are the mock's: the page adds nothing up.
 */
function quoteOf(lines: Line[], unit: number, checkout?: Checkout) {
  const total = lines.reduce((sum, line) => sum + unit * (line.quantity ?? 1), 0)
  const below = total < 500
  return {
    lines: lines.map((line) => ({
      price: money(unit * (line.quantity ?? 1)),
      items: [{ name: 'Espelho retrovisor', quantity: line.quantity ?? 1, unitPrice: money(unit), options: [], readyNow: false }],
    })),
    total: money(total),
    deposit: money(total / 2),
    depositPercent: 50,
    noDepositDue: checkout?.kind === 'balance',
    readyBy: '2026-12-12',
    freightToAgree: false,
    minimum: money(500),
    ...(below ? { belowMinimum: true, missingToMinimum: money(500 - total) } : {}),
    ...(checkout === undefined ? {} : { checkout: { kind: checkout.kind, amount: money(checkout.amount) } }),
  }
}

/** serveQuote replaces the mock's quote route. */
async function serveQuote(page: Page, unit: number, checkout?: Checkout): Promise<void> {
  await page.route('**/api/v1/store/quote', (route) => json(route, quoteOf((route.request().postDataJSON() as { lines: Line[] }).lines, unit, checkout)))
}

const awaitingOrder = (overrides: Record<string, unknown> = {}) => ({
  id: ids.kit,
  store: { name: 'Alta RPM', slug: 'altarpm' },
  number: 'P-0231',
  // The store's own status words: the page must not show them while the order awaits its payment.
  steps: [
    { label: 'Pedido recebido', state: 'current' },
    { label: 'Em produção', state: 'upcoming' },
  ],
  cancelled: false,
  awaitingDeposit: false,
  handover: 'pickup',
  pickupAddress: 'Rua das Flores, 10',
  items: [{ name: 'Espelho retrovisor', quantity: 1, options: [] }],
  total: money(8000),
  paid: money(0),
  balanceDue: money(8000),
  depositDue: money(0),
  linked: false,
  checkout: { state: 'awaiting', kind: 'balance', amount: money(8000), expiresAt: inHours(20) },
  ...overrides,
})

/** serveTracking answers the order of the link and, with `payment`, the online payment block. */
async function serveTracking(page: Page, order: Record<string, unknown>, payment = true): Promise<void> {
  await page.route('**/api/v1/store/track/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/payment')) {
      if (!payment) return json(route, { type: 'about:blank', title: 'Indisponível', status: 404, code: 'store_not_found' }, 404)
      return json(route, { enabled: true, number: 'P-0231', due: { kind: 'balance', amount: money(8000) }, minimum: money(500), belowMinimum: false, installments: [], clientPaysInterest: false, pix: null, card: null })
    }
    return json(route, { order, whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1' })
  })
}

test.describe('the minimum order and paying at checkout, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('a cart below R$ 5,00 says so everywhere and keeps Continuar off until it reaches it', async ({ page }) => {
    await mockStore(page)
    await serveQuote(page, 300)
    await page.goto('/monte')

    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    const bar = page.getByRole('complementary', { name: 'Resumo do pedido' })
    await expect(bar).toContainText('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.')
    await expectNoSideScroll(page)
    await bar.getByRole('button', { name: 'Ver pedido' }).click()

    await expect(page.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
    await expect(page.getByText('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Continuar' })).toBeDisabled()
    await expectNoSideScroll(page)

    // A second one reaches R$ 6,00: the quote no longer says it is below.
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Aumentar Espelho retrovisor' }).click()
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
    await expect(page.getByText('O pedido mínimo é R$ 5,00.')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Continuar' })).toBeEnabled()
  })

  test('Finalizar of a cart the server finds below the minimum shows the new quote and places nothing', async ({ page }) => {
    const store = await mockStore(page)
    await serveQuote(page, 800)
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()
    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()

    // The price fell meanwhile: the server refuses with the quote as it is now.
    await page.route('**/api/v1/store/orders', (route) =>
      json(route, { type: 'about:blank', title: 'Pedido mínimo', status: 400, code: 'below_minimum', quote: quoteOf([{ itemId: ids.mirror, quantity: 1 }], 300) }, 400),
    )
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

    await expect(page.getByText('O pedido mínimo é R$ 5,00. Faltam R$ 2,00.').first()).toBeVisible()
    await expect(page.getByRole('alert').filter({ hasText: 'O pedido mínimo é R$ 5,00.' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Fazer pedido e pagar' })).toBeDisabled()
    expect(store.orders).toHaveLength(0)
    await expectNoSideScroll(page)
  })

  test('Fazer pedido e pagar goes straight to the payment step, with the deadline and no PIX key', async ({ page }) => {
    await mockStore(page)
    await serveQuote(page, 8000, { kind: 'balance', amount: 8000 })
    const bodies: Record<string, unknown>[] = []
    await page.route('**/api/v1/store/orders', (route) => {
      bodies.push(route.request().postDataJSON() as Record<string, unknown>)
      return json(
        route,
        {
          number: 'P-0231',
          total: money(8000),
          deposit: money(0),
          noDepositDue: true,
          readyBy: '2026-12-12',
          trackingUrl: 'https://altarpm.encomendo.com.br/p/tok_abc123',
          replayed: false,
          whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1',
          confirmationEmail: false,
          checkout: { kind: 'balance', amount: money(8000), expiresAt: inHours(24) },
        },
        201,
      )
    })
    await serveTracking(page, awaitingOrder())
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await expect(page.getByRole('complementary', { name: 'Resumo do pedido' })).toContainText('Se o pedido for pago hoje.')
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()

    await expect(page.getByText('Pagar agora')).toBeVisible()
    await expect(page.getByText('Pedido todo, com o frete')).toBeVisible()
    await expect(page.getByText('Pagamento ao fazer o pedido, por Pix ou cartão.')).toBeVisible()
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByText('Para confirmar, pague o pedido de R$ 80,00 agora, por Pix ou cartão. Você tem 24 horas; sem o pagamento, o pedido é cancelado.')).toBeVisible()
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Fazer pedido e pagar' }))
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

    await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
    await expect(page.getByText(/Pague até \S+, \d{2}:\d{2} para confirmar o pedido\./).first()).toBeVisible()
    await expect(page.getByText('Total do pedido: R$ 80,00')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
    await expect(page.getByText('Chave PIX')).toHaveCount(0)
    await expect(page.getByText('Pagar depois, direto com a loja')).toHaveCount(0)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Pagar com Pix' }))

    expect(bodies[0]).toMatchObject({ expected: { totalCents: 8000, checkout: true } })
  })

  test('Acompanhar pedido of an order awaiting its payment hides the steps and the date and names the deadline', async ({ page }) => {
    await mockStore(page)
    await serveTracking(page, awaitingOrder())
    await page.goto('/p/tok_abc123')

    await expect(page.getByRole('heading', { name: 'Pedido P-0231' })).toBeVisible()
    await expect(page.getByText('Aguardando pagamento', { exact: true }).first()).toBeVisible()
    await expect(page.getByText(/Pague até \S+, \d{2}:\d{2} para confirmar o pedido\. Sem o pagamento, o pedido é cancelado\./)).toBeVisible()
    await expect(page.getByText('Total do pedido: R$ 80,00')).toBeVisible()
    await expect(page.getByText('Em produção')).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'Etapas' })).toHaveCount(0)
    await expect(page.getByText('Entrega prevista')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('Acompanhar pedido of an order the system cancelled unpaid says why, and what became of a late payment', async ({ page }) => {
    await mockStore(page)
    await serveTracking(
      page,
      awaitingOrder({
        cancelled: true,
        steps: [{ label: 'Cancelado', state: 'current' }],
        checkout: { state: 'expired', kind: 'balance', amount: money(8000), expiresAt: inHours(-3), latePayment: 'refunded' },
      }),
      false,
    )
    await page.goto('/p/tok_abc123')

    await expect(page.getByText('O pagamento não foi feito em 24 horas, e o pedido foi cancelado. Para comprar, faça um novo pedido.')).toBeVisible()
    await expect(page.getByText('Pagamento devolvido. O valor volta pela mesma forma de pagamento.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Voltar à loja' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Pagar com Pix' })).toHaveCount(0)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('link', { name: 'Voltar à loja' }))
  })
})
