import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test'

import { publishStorePage, seedPortalCatalog } from './m7-support'
import { apiSession, apiStatus, createStore, expectNoSideScroll, expectSheetFits, signUp, unique, type Api } from './support'

// Helpers the milestone 10 real-stack flows share (payments.spec.ts and
// phone-payments.spec.ts): a store with a published page, its Asaas account
// opened and approved on the stack's fake Asaas (cmd/fakeasaas, the compose
// profile "payments"), and the fake's dev endpoints a test uses to play
// Asaas's part: approve an account, pay a payment. Run them with
//   E2E_BASE_URL=http://admin.localhost:{WEB_PORT}
//   E2E_MAILPIT_URL=http://localhost:{MAILPIT_PORT}
//   E2E_FAKEASAAS_URL=http://localhost:{FAKEASAAS_PORT}
// against a stack started with ASAAS_ENABLED=true (deploy/README.md). With
// payments off on the stack, or no E2E_FAKEASAAS_URL, the tests skip.

/** fakeAsaasUrl is the fake Asaas as the machine running the tests reaches it. */
export const fakeAsaasUrl = (process.env.E2E_FAKEASAAS_URL ?? '').replace(/\/$/, '')

/** shotsDir, when set (E2E_SHOTS_DIR), is where the flows save a screenshot of each key screen. */
const shotsDir = process.env.E2E_SHOTS_DIR ?? ''

/** testCpf is a CPF with valid check digits that belongs to nobody, for the payer and the account forms. */
export const testCpf = '529.982.247-25'

/** Size is the screen a flow runs at: the desktop project or the 390 x 844 phone project. */
export type Size = 'desktop' | 'phone'

/**
 * shot saves a screenshot as {size}-{name}.png in E2E_SHOTS_DIR, and checks a
 * phone page never scrolls sideways. A page is shot whole; an open dialog
 * (`sheet`, by its name) is shot as the screen shows it, and at phone size it
 * must fill the screen with its buttons in view.
 */
export async function shot(page: Page, size: Size, name: string, sheet?: { name: string; buttons: string[] }): Promise<void> {
  if (size === 'phone') await expectNoSideScroll(page)
  if (size === 'phone' && sheet !== undefined) await expectSheetFits(page, sheet.name, sheet.buttons)
  if (shotsDir !== '') await page.screenshot({ path: `${shotsDir}/${size}-${name}.png`, fullPage: sheet === undefined })
}

/**
 * skipWithoutPayments skips the test when the stack's online payments are off
 * (every payment route answers 404 with ASAAS_ENABLED off) or the fake's
 * address was not given. `email` is a signed-up owner of a store.
 */
export async function skipWithoutPayments(request: APIRequestContext, email: string): Promise<void> {
  test.skip(fakeAsaasUrl === '', 'set E2E_FAKEASAAS_URL to the stack\'s fake Asaas')
  const status = await apiStatus(request, email, '/api/v1/admin/payments/account')
  test.skip(status === 404, 'online payments are off on this stack (ASAAS_ENABLED=false)')
  expect(status, 'GET /admin/payments/account').toBe(200)
}

/**
 * fakeAccountId reads the fake's dev page and returns the id of the account
 * whose site is the store page of `slug`: the account Encomendo opened for
 * that store. Each test's store has a slug of its own, so parallel tests never
 * see each other's accounts.
 */
export async function fakeAccountId(request: APIRequestContext, slug: string): Promise<string> {
  let id = ''
  await expect
    .poll(async () => {
      const html = await (await request.get(`${fakeAsaasUrl}/dev`)).text()
      for (const row of html.matchAll(/<tr><td><code>([^<]+)<\/code><\/td><td>[^<]*<br>([^<]*)<\/td>/g)) {
        if (row[2]?.includes(`//${slug}.`) === true) id = row[1] ?? ''
      }
      return id
    }, { message: `the fake's account for ${slug}` })
    .not.toBe('')
  return id
}

/** approveOnFake approves the store's account on the fake, which sends Asaas's ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED webhook. */
export async function approveOnFake(request: APIRequestContext, slug: string): Promise<void> {
  const id = await fakeAccountId(request, slug)
  const done = await request.post(`${fakeAsaasUrl}/dev/accounts/${id}/status`, { form: { status: 'APPROVED' } })
  expect(done.ok(), `approve ${id} on the fake: ${done.status()}`).toBe(true)
}

/** payOnFake pays one payment on the fake (every payment of its installment), as the client's bank would. */
export async function payOnFake(request: APIRequestContext, paymentId: string): Promise<void> {
  const done = await request.post(`${fakeAsaasUrl}/dev/payments/${paymentId}/pay`)
  expect(done.ok(), `pay ${paymentId} on the fake: ${done.status()} ${await done.text()}`).toBe(true)
}

/**
 * pixPaymentId is the fake's payment id inside a Pix code: the fake writes it
 * into the copy-and-paste payload (asaasfake pixPayload), so the test can pay
 * the very code the page showed.
 */
export function pixPaymentId(payload: string): string {
  const id = /cobv\/(pay_1_[0-9a-f]{14})/.exec(payload)?.[1]
  expect(id, `a fake payment id in the Pix code ${payload}`).toBeDefined()
  return id ?? ''
}

/**
 * openPix fills the payer step that "Pagar com Pix" opens inside `block` and
 * sends it, and returns the fake's id of the payment the Pix code pays. The
 * code itself is read from the API's answer, as the page received it.
 */
export async function openPix(page: Page, block: Locator): Promise<string> {
  await block.getByRole('button', { name: 'Pagar com Pix' }).click()
  await block.getByLabel('Nome de quem paga').fill('Rafael Lima')
  // The order keeps the CPF typed on Finalizar (ADR 0042): the payer uses it, so no CPF is typed here.
  await expect(block.getByLabel('Usar o CPF/CNPJ informado no pedido')).toBeChecked()
  await expect(block.getByLabel('CPF de quem paga')).toHaveCount(0)
  const answer = page.waitForResponse((response) => response.request().method() === 'POST' && /\/payment\/pix$/.test(new URL(response.url()).pathname))
  await block.getByRole('button', { name: 'Pagar com Pix' }).click()
  const response = await answer
  expect(response.status(), `POST ${response.url()}`).toBeLessThan(300)
  const { payload } = (await response.json()) as { payload: string }
  await expect(block.getByRole('img', { name: 'QR Code do Pix' })).toBeVisible()
  await expect(block.getByRole('button', { name: 'Copiar código Pix' })).toBeVisible()
  await expect(block.getByText('Esperando o pagamento…')).toBeVisible()
  return pixPaymentId(payload)
}

/**
 * ownPaymentAddress gives the store page payment calls of `page` (the Pix
 * code, the card payment, the block and its check) an address of their own,
 * as ownClientAddresses does for the order: the API allows 20 payments per 10
 * minutes per IP (ADR 0021, amended by ADR 0039), and the suite runs from one
 * machine. The local compose stack trusts the private ranges (local only).
 */
export async function ownPaymentAddress(page: Page): Promise<void> {
  // 198.18.0.0/15 is the benchmarking range: public as far as the API is concerned, never a real client.
  const address = `198.19.${Math.floor(Math.random() * 256)}.${1 + Math.floor(Math.random() * 254)}`
  await page.route(/\/api\/v1\/store\/track\/[^/]+\/payment(\/(pix|card|check))?$/, (route) =>
    route.continue({ headers: { ...route.request().headers(), 'x-forwarded-for': address } }),
  )
}

/** paymentBlock is the store page's payment block (Pedido feito, Acompanhar pedido), found by its heading. */
export function paymentBlock(page: Page, heading: string | RegExp): Locator {
  return page.locator('section').filter({ has: page.getByRole('heading', { level: 2, name: heading }) })
}

/** accountInput is the "Dados da conta" form of a person, as the API takes it. */
export function accountInput(email: string): Record<string, unknown> {
  return {
    terms: 1,
    name: 'Elisa Prado',
    email,
    cpfCnpj: testCpf,
    birthDate: '1985-03-04',
    companyType: null,
    mobilePhone: '92991234567',
    incomeCents: 500000,
    street: 'Rua das Flores',
    number: '10',
    complement: '',
    district: 'Centro',
    postalCode: '69005-010',
  }
}

/**
 * openApprovedAccount opens the store's Asaas account through the API, approves
 * it on the fake and reads the state back, then sets who pays the installment
 * cost. Configurações › Pagamento has its own UI flow (the first test).
 */
export async function openApprovedAccount(api: Api, request: APIRequestContext, slug: string, installmentCost: 'store' | 'client'): Promise<void> {
  await api.send('POST', '/api/v1/admin/payments/account', accountInput(`asaas-${slug}@e2e.test`), { 'idempotency-key': `${slug}-account` })
  await approveOnFake(request, slug)
  await expect
    .poll(async () => (await api.send<{ state?: string }>('POST', '/api/v1/admin/payments/account/refresh', {})).state, { message: 'the account reads approved' })
    .toBe('approved')
  await api.send('PUT', '/api/v1/admin/payments/account/installment-cost', { installmentCost })
}

/**
 * requirePayments fails (rather than skips) when the stack cannot take store
 * page orders: since ADR 0048 a store page order is paid only through Asaas,
 * so every real-stack flow that orders needs `ASAAS_ENABLED=true` on the
 * stack (compose profile "payments") and `E2E_FAKEASAAS_URL`. `email` is a
 * signed-up owner of a store.
 */
export async function requirePayments(request: APIRequestContext, email: string): Promise<void> {
  expect(fakeAsaasUrl, 'store page orders are paid only through Asaas (ADR 0048): set E2E_FAKEASAAS_URL to the stack\'s fake Asaas').not.toBe('')
  const status = await apiStatus(request, email, '/api/v1/admin/payments/account')
  expect(status, 'GET /admin/payments/account: start the stack with ASAAS_ENABLED=true and COMPOSE_PROFILES=payments').toBe(200)
}

/**
 * takeOrders makes the store of `slug` take orders through its page: it opens
 * its Asaas account through the API and approves it on the fake (ADR 0048).
 * `email` is the owner's, whose session `api` holds.
 */
export async function takeOrders(api: Api, request: APIRequestContext, owner: { email: string; slug: string }): Promise<void> {
  await requirePayments(request, owner.email)
  await openApprovedAccount(api, request, owner.slug, 'store')
}

/**
 * payCheckout pays the order a client's page waits for, by Pix, through the
 * fake Asaas: it opens "Forma de pagamento" (Pedido feito or Acompanhar
 * pedido), pays the code the page showed and waits for "Sinal recebido!" or
 * "Pagamento recebido!". It returns which one the page said.
 */
export async function payCheckout(shop: Page, request: APIRequestContext): Promise<string> {
  await ownPaymentAddress(shop)
  const payment = await openPix(shop, paymentBlock(shop, 'Forma de pagamento'))
  await payOnFake(request, payment)
  const received = shop.getByRole('heading', { name: /^(Sinal|Pagamento) recebido!$/ })
  await expect(received).toBeVisible({ timeout: 60_000 })
  return (await received.innerText()).trim()
}

/** PaymentStore is a store with a published page and, unless asked otherwise, an approved Asaas account. */
export interface PaymentStore {
  owner: { email: string; slug: string }
  api: Api
  kit: string
  item: string
  secondItem: string
  itemId: string
}

/**
 * paymentStore signs an owner up on `page` (left on Hoje), makes the store,
 * seeds the catalog (a R$ 520,00 kit of a R$ 450,00 and a R$ 120,00 item, 50%
 * sinal) and publishes the store page through the API, skips the test when the
 * stack has no online payments, and opens and approves the Asaas account when
 * `installmentCost` is given.
 */
export async function paymentStore(page: Page, request: APIRequestContext, label: string, installmentCost: 'store' | 'client' | null): Promise<PaymentStore> {
  const owner = unique(label)
  await signUp(page, 'Elisa Prado', owner.email)
  await createStore(page, 'Oficina Pix', owner.slug)
  await skipWithoutPayments(request, owner.email)
  const api = await apiSession(request, owner.email)
  const catalog = await seedPortalCatalog(api, true)
  await publishStorePage(api, 'Escapamentos e filtros')
  if (installmentCost !== null) await openApprovedAccount(api, request, owner.slug, installmentCost)
  return { owner, api, kit: catalog.kit, item: catalog.item, secondItem: catalog.secondItem, itemId: catalog.itemId }
}

/** orderId finds the id of order `number` ("P-0001") through the API. */
export async function orderId(api: Api, number: string): Promise<string> {
  const page = await api.send<{ items: { id: string; number: string }[] }>('GET', `/api/v1/admin/orders?scope=all&q=${encodeURIComponent(number)}`)
  const found = page.items.find((order) => order.number === number)
  expect(found, `order ${number}`).toBeDefined()
  return found?.id ?? ''
}
