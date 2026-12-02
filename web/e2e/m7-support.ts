import { expect, type Page } from '@playwright/test'

import { itemPhoto, type Api } from './support'

// Helpers the milestone 7 real-stack flows share (portal.spec.ts,
// store-real.spec.ts and their phone twins): the store page's addresses, a
// store's catalog and page seeded through the API where the UI path is covered
// by another spec, and the Página da loja tabs filled through the UI.

/** adminPort is the port the stack's nginx answers on: the admin, every store host and `conta` share it. */
export function stackPort(): string {
  return new URL(process.env.E2E_BASE_URL ?? 'http://admin.localhost:8080').port
}

/** storeOrigin is the address of a store's page on the stack, `{slug}.localhost:{port}`. */
export function storeOrigin(slug: string): string {
  return `http://${slug}.localhost:${stackPort()}`
}

/** contaOrigin is the client area's address on the stack, `conta.localhost:{port}`. */
export const contaOrigin = (): string => `http://conta.localhost:${stackPort()}`

/** PortalCatalog names what seedPortalCatalog made. */
export interface PortalCatalog {
  supplier: string
  item: string
  itemId: string
  kit: string
  kitId: string
  /** secondItem is the other item of the kit, sold on its own too. */
  secondItem: string
}

/**
 * seedPortalCatalog makes a supplier, two made-to-order items and a kit
 * holding both, through the API. `published` is the "No portal" switch: leave
 * it off to flip it in Catálogo. `fits` are "Serve em" value ids both items and the kit serve. The supplier's name and the costs are what the
 * store page must never show (ADR 0033).
 */
export async function seedPortalCatalog(api: Api, published: boolean, fits: string[] = []): Promise<PortalCatalog> {
  const supplier = await api.send<{ id: string }>('POST', '/api/v1/admin/suppliers', { name: 'Escapes do Sul', whatsappPhone: '5511987654321' })
  const item = async (name: string, priceCents: number, leadDays: number, costCents: number): Promise<string> => {
    const created = await api.send<{ id: string }>('POST', '/api/v1/admin/catalog/items', {
      name,
      description: '',
      categoryId: null,
      sourcingMode: 'to_order',
      priceCents,
      mainSupplier: { supplierId: supplier.id, leadDays, costCents },
      attributeValueIds: fits,
      options: [],
      published,
    })
    return created.id
  }
  const first = await item('Escapamento esportivo', 45000, 5, 28000)
  const second = await item('Filtro de ar', 12000, 3, 7000)
  const kit = await api.send<{ id: string }>('POST', '/api/v1/admin/catalog/kits', {
    name: 'Kit esportivo',
    description: 'Escapamento e filtro para quem quer mais fôlego.',
    priceCents: 52000,
    swapDiscount: 'keep',
    assemblyDays: null,
    safetyMarginDays: null,
    items: [
      { itemId: first, quantity: 1, swappable: false, alternativeItemIds: [] },
      { itemId: second, quantity: 1, swappable: false, alternativeItemIds: [] },
    ],
    attributeValueIds: fits,
    published,
  })
  return { supplier: 'Escapes do Sul', item: 'Escapamento esportivo', itemId: first, kit: 'Kit esportivo', kitId: kit.id, secondItem: 'Filtro de ar' }
}

/**
 * pixKey is the random PIX key the store page shows after an order. It is a
 * made-up UUID for the test store, not a secret: a store's PIX key is shown to
 * every client who orders, so gitleaks's generic-key rule is a false positive.
 */
export const pixKey = '3f1c2d4e-5a6b-47c8-9d0e-1a2b3c4d5e6f' // gitleaks:allow

interface Version {
  version: number
}

/**
 * publishStorePage sets a store's page through the API (the Página da loja
 * screen has its own UI flow, portal.spec.ts): a colour, the short
 * description, the pickup address and a PIX key, then Publicar. It returns
 * nothing: the page is read back from the stack by the store specs.
 */
export async function publishStorePage(api: Api, description: string): Promise<void> {
  let page = await api.send<Version>('GET', '/api/v1/admin/portal')
  page = await api.send<Version>('PUT', '/api/v1/admin/portal/look', { colour: 'vinho', version: page.version })
  page = await api.send<Version>('PUT', '/api/v1/admin/portal/info', {
    info: { description, hours: 'Seg a sex, 9h às 18h', pickupAddress: 'Rua das Flores, 10', extra: [] },
    version: page.version,
  })
  page = await api.send<Version>('PUT', '/api/v1/admin/portal/pix', { pix: { kind: 'random', key: pixKey, receiver: 'Oficina Teste' }, version: page.version })
  await api.send('POST', '/api/v1/admin/portal/publish', { version: page.version })
}

/**
 * fillPortalTabs walks Página da loja's tabs the way an owner does: it picks
 * the Motos template, the Vinho colour, the info and a PIX key, saving each
 * tab, and returns when the last save is shown. It works at desktop and phone
 * width: the tabs and their Salvar buttons are the same.
 */
export async function fillPortalTabs(page: Page, description: string): Promise<void> {
  await page.getByRole('tab', { name: 'Modelo' }).click()
  await page.getByRole('button', { name: 'Usar este modelo, Motos' }).click()
  await page.getByRole('dialog', { name: 'Usar o modelo Motos?' }).getByRole('button', { name: 'Usar modelo' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Modelo Motos em uso.' })).toBeVisible()

  await page.getByRole('tab', { name: 'Identidade e cores' }).click()
  // The logo goes straight to the object store, then is confirmed to the API.
  await page.getByLabel('Enviar logo').setInputFiles(itemPhoto)
  await expect(page.getByRole('img', { name: 'Logo atual' })).toBeVisible()
  await page.getByLabel('Vinho').check()
  await page.getByRole('button', { name: 'Salvar' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Página da loja salva.' })).toBeVisible()

  await page.getByRole('tab', { name: 'Informações' }).click()
  await page.getByLabel('Descrição curta').fill(description)
  await page.getByLabel('Horário').fill('Seg a sex, 9h às 18h')
  await page.getByLabel('Endereço para retirada').fill('Rua das Flores, 10')
  await page.getByRole('button', { name: 'Salvar' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Página da loja salva.' })).toBeVisible()

  await page.getByRole('tab', { name: 'Pagamento' }).click()
  await page.getByLabel('Chave', { exact: true }).fill(pixKey)
  await page.getByLabel('Nome de quem recebe').fill('Oficina Teste')
  await page.getByRole('button', { name: 'Salvar' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Página da loja salva.' })).toBeVisible()
}

/** switchOnPortal turns "No portal" on for an item or kit row of Catálogo, named as its switch is: "Mostrar {name} na página da loja". */
export async function switchOnPortal(page: Page, name: string): Promise<void> {
  const toggle = page.getByRole('switch', { name: `Mostrar ${name} na página da loja` })
  // The switch is controlled: it moves only when the saved item says so, so click and wait.
  await toggle.click()
  await expect(toggle).toBeChecked()
}

/**
 * ownClientAddresses gives the client calls of `page` (the emailed code, its
 * check and the store page's order) an address of their own, so a run does not
 * spend the machine's one address on the API's per-IP limits (ten codes an
 * hour, ADR 0021 and 0033). The local compose stack trusts the private ranges,
 * so a client on its published port picks its own rate-limit key (accepted for
 * local stacks only). The page's other requests carry no extra header.
 */
export async function ownClientAddresses(page: Page): Promise<void> {
  // 198.18.0.0/15 is the benchmarking range: public as far as the API is concerned, never a real client.
  const address = `198.18.${Math.floor(Math.random() * 256)}.${1 + Math.floor(Math.random() * 254)}`
  await page.route(/\/(auth\/client\/email-code(\/verify)?|api\/v1\/store\/orders)$/, (route) =>
    route.continue({ headers: { ...route.request().headers(), 'x-forwarded-for': address } }),
  )
}
