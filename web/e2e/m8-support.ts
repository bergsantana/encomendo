import { expect, type APIRequestContext, type Browser, type BrowserContext, type Page, test } from '@playwright/test'

import { takeOrders } from './m10-payments-support'
import { ownClientAddresses, publishStorePage, seedPortalCatalog, storeOrigin } from './m7-support'
import { apiSession, createStore, fillDocument, latestEmail, password, placeOrder, signUp, unique, validCpf, type Api } from './support'

// Helpers the milestone 8 real-stack flows share (atividade.spec.ts,
// conta.spec.ts, store-delete-account.spec.ts and their phone twins): team
// members who join through the invitation link, a catalog item the specs can
// change, and the status the sinal moves an order to, read from the store's
// own workflow (rule 9: no status key or label is written in a spec).

/** TeamRole is a role an invitation can give. */
export type TeamRole = 'admin' | 'staff' | 'viewer'

/** Member is a team member's browser, signed in. Close `context` when the test is done. */
export interface Member {
  context: BrowserContext
  page: Page
  email: string
}

/**
 * ownClientAddress gives the calls of a guest's context the client address of
 * its own, so the invitation limits (ADR 0021) are never shared across the
 * suite from the one address of the machine. The local compose stack trusts
 * the private ranges (accepted for local stacks only).
 */
async function ownClientAddress(context: BrowserContext): Promise<void> {
  // 198.18.0.0/15 is the benchmarking range: public as far as the API is concerned, never a real client.
  const address = `198.18.${Math.floor(Math.random() * 256)}.${1 + Math.floor(Math.random() * 254)}`
  await context.route('**/auth/invitations/*', (route) => route.continue({ headers: { ...route.request().headers(), 'x-forwarded-for': address } }))
}

/**
 * deviceOptions are the size and touch settings of the project under test, so
 * a second browser context looks like the first: a phone project's members
 * get the 390 x 844 touch screen too.
 */
function deviceOptions(): { viewport?: { width: number; height: number } | null; isMobile?: boolean; hasTouch?: boolean; userAgent?: string; deviceScaleFactor?: number } {
  const { viewport, isMobile, hasTouch, userAgent, deviceScaleFactor } = test.info().project.use
  return { viewport, isMobile, hasTouch, userAgent, deviceScaleFactor }
}

/**
 * joinTeam invites `email` with `role` through the owner's API session, opens
 * the emailed link in a browser of its own and accepts it, as a real invitee
 * does. The member's account gets `password` from support.ts, so apiSession
 * can sign it in later.
 */
export async function joinTeam(browser: Browser, request: APIRequestContext, owner: Api, person: { name: string; email: string; role: TeamRole }): Promise<Member> {
  await owner.send('POST', '/api/v1/admin/invitations', { email: person.email, role: person.role })
  const link = /http\S*\/convite#token=[\w-]+/.exec(await latestEmail(request, person.email))?.[0]
  expect(link, 'the invitation link in the email').toBeDefined()
  // The email's link points at the API's configured admin origin; rebuild it on E2E_BASE_URL so the test stays on the stack under test.
  const url = new URL(link ?? '')
  const context = await browser.newContext({ baseURL: process.env.E2E_BASE_URL, locale: 'pt-BR', ...deviceOptions() })
  await ownClientAddress(context)
  const page = await context.newPage()
  await page.goto(new URL(url.pathname + url.hash, process.env.E2E_BASE_URL).toString())
  await page.getByLabel('Nome').fill(person.name)
  await page.getByLabel('Senha', { exact: true }).fill(password)
  await page.getByLabel('Confirmar senha').fill(password)
  await page.getByRole('button', { name: 'Aceitar convite' }).click()
  await expect(page).toHaveURL(/\/hoje$/)
  return { context, page, email: person.email }
}

/** WorkflowStatus is a status of the store's list, with its words for staff and for clients. */
export interface WorkflowStatus {
  key: string
  label: string
  clientLabel: string
  phase: string
}

/**
 * statusAfterDeposit is the status the sinal moves an order to: the first one
 * after the last status of phase awaiting_deposit in the store's own list
 * (ADR 0034). It is read from the settings, so a store with another list, or
 * a template with other words, changes nothing in the specs.
 */
export async function statusAfterDeposit(api: Api): Promise<WorkflowStatus> {
  const settings = await api.send<{ statusWorkflow: { statuses: WorkflowStatus[] } }>('GET', '/api/v1/admin/settings')
  const statuses = settings.statusWorkflow.statuses
  const last = statuses.map((status) => status.phase).lastIndexOf('awaiting_deposit')
  expect(last, 'the list has a status waiting for the sinal').toBeGreaterThanOrEqual(0)
  const next = statuses[last + 1]
  if (next === undefined) throw new Error('no status follows the one waiting for the sinal')
  return next
}

/** SellableItem is a catalog item the activity specs change: its id, name and the input that made it. */
export interface SellableItem {
  id: string
  name: string
  supplierId: string
  priceCents: number
  costCents: number
}

/**
 * seedSellableItem makes a supplier and a made-to-order item priced at
 * R$ 450,00 with a cost of R$ 280,00, through the API. Catálogo has its own UI
 * flows (catalogo.spec.ts); Atividade only needs changes to read.
 */
export async function seedSellableItem(api: Api, name: string): Promise<SellableItem> {
  const supplier = await api.send<{ id: string }>('POST', '/api/v1/admin/suppliers', { name: 'Escapes do Sul', whatsappPhone: '5511987654321' })
  const item = { name, priceCents: 45000, costCents: 28000 }
  const created = await api.send<{ id: string }>('POST', '/api/v1/admin/catalog/items', itemInput({ ...item, supplierId: supplier.id }))
  return { ...item, id: created.id, supplierId: supplier.id }
}

function itemInput(item: { name: string; supplierId: string; priceCents: number; costCents: number }): Record<string, unknown> {
  return {
    name: item.name,
    description: '',
    categoryId: null,
    sourcingMode: 'to_order',
    priceCents: item.priceCents,
    mainSupplier: { supplierId: item.supplierId, leadDays: 5, costCents: item.costCents },
    attributeValueIds: [],
    options: [],
    published: true,
  }
}

/** changeItem saves `change` over the item with the version just read, and returns the item as it is now. */
export async function changeItem(api: Api, item: SellableItem, change: Partial<Pick<SellableItem, 'priceCents' | 'costCents'>>): Promise<SellableItem> {
  const current = await api.send<{ version: number }>('GET', `/api/v1/admin/catalog/items/${item.id}`)
  const next = { ...item, ...change }
  await api.send('PUT', `/api/v1/admin/catalog/items/${item.id}`, { ...itemInput(next), version: current.version })
  return next
}

/** ActivityStore is a store whose owner has already made changes Atividade can show. */
export interface ActivityStore {
  owner: { email: string; slug: string }
  api: Api
  item: SellableItem
  /** orderNumber is "P-0001": the order the owner placed and released with the sinal. */
  orderNumber: string
}

/**
 * seedActivityStore signs an owner up, makes a store and leaves real writes
 * behind through the API: a supplier and an item, a price change, a cost
 * change, and an order with its sinal. Each is a row of the audit log. `page`
 * stays on the owner's Hoje.
 */
export async function seedActivityStore(page: Page, request: APIRequestContext): Promise<ActivityStore> {
  const owner = unique('atividade')
  await signUp(page, 'Elisa Prado', owner.email)
  await createStore(page, 'Oficina Atividade', owner.slug)
  const api = await apiSession(request, owner.email)
  let item = await seedSellableItem(api, 'Escapamento esportivo')
  item = await changeItem(api, item, { priceCents: 49000 })
  item = await changeItem(api, item, { costCents: 30000 })
  const order = await placeOrder(api, item.id, owner.slug, true)
  return { owner, api, item, orderNumber: order.number }
}

/** PublishedStore is a store with a catalog and a published page, where a client can order. */
export interface PublishedStore {
  owner: { email: string; slug: string }
  api: Api
  kit: string
}

/**
 * publishStore signs an owner up on `page`, makes the store, seeds a catalog,
 * publishes the store page and has its Asaas account approved on the fake,
 * through the API where the UI path is covered by another spec
 * (portal.spec.ts, catalogo.spec.ts, payments.spec.ts).
 */
export async function publishStore(page: Page, request: APIRequestContext, label: string): Promise<PublishedStore> {
  const owner = unique(label)
  await signUp(page, 'Elisa Prado', owner.email)
  await createStore(page, 'Oficina Conta', owner.slug)
  const api = await apiSession(request, owner.email)
  const catalog = await seedPortalCatalog(api, true)
  await publishStorePage(api, 'Escapamentos e filtros')
  // A store page order is paid only through Asaas (ADR 0048): the store takes orders once its account is approved.
  await takeOrders(api, request, owner)
  return { owner, api, kit: catalog.kit }
}

/** StoreOrder is an order a client placed on the store page. */
export interface StoreOrder {
  number: string
  /** trackingLink is the client's private link to the order. */
  trackingLink: string
}

/**
 * placeStoreOrder is a client's order on `shop`, a page of the same browser
 * context: the kit, Ver pedido, Continuar, the contact, Fazer pedido e pagar.
 * It returns the number and the tracking link the confirmation shows; the
 * order then waits for its payment (ADR 0048), which `payCheckout` makes. The
 * client's address gets its own rate-limit key (ownClientAddresses).
 */
export async function placeStoreOrder(shop: Page, slug: string, client: { name: string; phone: string; email?: string }): Promise<StoreOrder> {
  await ownClientAddresses(shop)
  await shop.goto(`${storeOrigin(slug)}/?secao=kits`)
  await shop.getByRole('button', { name: /^Ver kit / }).first().click()
  await shop.getByRole('button', { name: 'Adicionar ao pedido' }).click()
  await expect(shop.getByText('Kit adicionado ao pedido.')).toBeVisible()
  await shop.getByRole('button', { name: 'Ver pedido' }).first().click()
  await expect(shop.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
  await shop.getByRole('button', { name: 'Continuar' }).click()
  await shop.getByLabel('Nome', { exact: true }).fill(client.name)
  await shop.getByLabel('WhatsApp').fill(client.phone)
  await fillDocument(shop, validCpf)
  if (client.email !== undefined) await shop.getByLabel('E-mail').fill(client.email)
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  const heading = shop.getByRole('heading', { name: /^Pedido P-\d{4}: falta pagar$/ })
  await expect(heading).toBeVisible()
  const number = /P-\d{4}/.exec(await heading.innerText())?.[0] ?? ''
  const trackingLink = (await shop.getByText(/\/p\/\S+$/).textContent())?.trim() ?? ''
  expect(trackingLink).toContain('/p/')
  return { number, trackingLink }
}
