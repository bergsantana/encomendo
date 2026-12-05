import { expect, type APIRequestContext, type Page } from '@playwright/test'

import { payCheckout, takeOrders } from './m10-payments-support'
import { ownClientAddresses, publishStorePage, seedPortalCatalog, storeOrigin } from './m7-support'
import { apiSession, createStore, expectNoSideScroll, expectThumbSized, fillDocument, signUp, unique, validCpf } from './support'

// The milestone 11 store page flow (ADR 0038), shared by store-frete.spec.ts (desktop) and
// phone-store-frete.spec.ts (390 x 844) against the real stack: the owner fills the Tabela de
// frete, a client calculates the frete on a kit, chooses an option at Finalizar and places the
// order, the frete stays out of the sinal, and once the store types a tracking code the client's
// link shows Envio. Everything a client's browser receives is checked for what it must never
// hold: a label's cost, Melhor Envio's ids, a supplier, the store's document. Melhor Envio itself
// (a label bought from the sandbox balance, webhooks, polling) is the milestone's last step.

/** internal is what no answer to a client may hold (rule 7, ADR 0038). */
const internal = /labelCost|melhorEnvio|melhor_envio|Escapes do Sul|supplier|fornecedor|originDocument|"cost"|margin|margem/i

/** FreteFlow says how the flow checks the size: at phone width it also looks for sideways scroll and 48 px targets. */
export interface FreteFlow {
  phone: boolean
}

interface Version {
  version: number
}

/** ownQuoteAddress makes the client's quote calls carry an address of their own, so the suite never shares the `store-freight` limit of one IP. */
async function ownQuoteAddress(page: Page): Promise<void> {
  const address = `198.18.${Math.floor(Math.random() * 256)}.${1 + Math.floor(Math.random() * 254)}`
  await page.route(/\/api\/v1\/store\/shipping\/quote$/, (route) => route.continue({ headers: { ...route.request().headers(), 'x-forwarded-for': address } }))
}

/**
 * runFreteFlow runs the whole flow on `admin`, an admin page of the stack at the size
 * under test, and a store page opened in the same browser context.
 */
export async function runFreteFlow(admin: Page, request: APIRequestContext, { phone }: FreteFlow): Promise<void> {
  const owner = unique(phone ? 'fonefrete' : 'frete')
  const storeName = 'Oficina Frete'

  // The store, its catalog and the Tabela de frete: two rules for all of Brazil, so both are offered for any CEP.
  await signUp(admin, 'Elisa Prado', owner.email)
  await createStore(admin, storeName, owner.slug)
  const api = await apiSession(request, owner.email)
  const catalog = await seedPortalCatalog(api, true)
  await publishStorePage(api, 'Escapamentos e filtros')
  // The store page takes orders only with its Asaas account approved (ADR 0048).
  await takeOrders(api, request, owner)
  const settings = await api.send<Version>('GET', '/api/v1/admin/shipping/settings')
  await api.send('PUT', '/api/v1/admin/shipping/rules', {
    rules: [
      { label: 'Entrega local', region: 'all', priceCents: 1500, days: 1 },
      { label: 'Transportadora econômica', region: 'all', priceCents: 3000, days: 5 },
    ],
    version: settings.version,
  })

  const shop = await admin.context().newPage()
  await ownClientAddresses(shop)
  await ownQuoteAddress(shop)
  const answers: string[] = []
  shop.on('response', (response) => {
    if (!/\/api\/v1\/(store|me)\//.test(response.url())) return
    void response.text().then((text) => answers.push(text), () => undefined)
  })
  const sized = async (): Promise<void> => {
    if (phone) await expectNoSideScroll(shop)
  }

  // Calcular frete on the kit detail: the options with price, name and carrier days.
  await shop.goto(`${storeOrigin(owner.slug)}/?secao=kits`)
  await shop.getByRole('button', { name: `Ver kit ${catalog.kit}` }).click()
  await expect(shop.getByRole('heading', { name: 'Calcular frete' })).toBeVisible()
  if (phone) await expectThumbSized(48, shop.getByLabel('CEP'), shop.getByRole('button', { name: 'Calcular' }))
  await shop.getByLabel('CEP').fill('69050-000')
  await shop.getByRole('button', { name: 'Calcular' }).click()
  await expect(shop.getByText('Entrega local')).toBeVisible()
  await expect(shop.getByText(/R\$\s15,00/)).toBeVisible()
  await expect(shop.getByText('Chega em até 1 dia útil depois de enviado')).toBeVisible()
  await expect(shop.getByText('Transportadora econômica')).toBeVisible()
  await expect(shop.getByText('Chega em até 5 dias úteis depois de enviado')).toBeVisible()
  await expect(shop.getByText('O prazo da transportadora começa quando o pedido sai da loja.')).toBeVisible()
  await sized()
  await shop.getByRole('button', { name: 'Adicionar ao pedido' }).click()
  await expect(shop.getByText('Kit adicionado ao pedido.')).toBeVisible()
  await shop.getByRole('button', { name: 'Ver pedido' }).first().click()
  await expect(shop.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
  await shop.getByRole('button', { name: 'Continuar' }).click()

  // Finalizar: the CEP of the calculator is there already, and an option is required.
  await expect(shop.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
  await shop.getByLabel('Nome', { exact: true }).fill('Rafael Lima')
  await shop.getByLabel('WhatsApp').fill('(92) 99123-4567')
  await fillDocument(shop, validCpf)
  await shop.getByLabel('Entrega', { exact: true }).check()
  await expect(shop.getByLabel('CEP')).toHaveValue('69050-000')
  await shop.getByLabel('Rua').fill('Rua das Palmeiras')
  await shop.getByLabel('Cidade').fill('Manaus')
  await shop.getByLabel('UF').selectOption('AM')
  const local = shop.getByRole('radio', { name: /Entrega local/ })
  await expect(local).toBeVisible()
  if (phone) await expectThumbSized(48, local, shop.getByRole('radio', { name: /Transportadora econômica/ }), shop.getByRole('button', { name: 'Fazer pedido e pagar' }))
  await expect(shop.getByText('CPF de quem')).toHaveCount(0)
  await sized()
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  await expect(shop.getByText('Escolha uma opção de frete.')).toBeVisible()

  // The frete is the server's, outside the sinal: 50% of the kit's R$ 520,00, not of R$ 535,00.
  await local.check()
  await expect(shop.getByText(/Frete \(Entrega local\): R\$\s15,00/)).toBeVisible()
  await expect(shop.getByText(/Total\s*R\$\s535,00/)).toBeVisible()
  await expect(shop.getByText(/Pagar agora\s*R\$\s260,00/)).toBeVisible()
  await expect(shop.getByText('Sinal (50%)')).toBeVisible()
  await expect(shop.getByText('O frete não entra no sinal.')).toBeVisible()
  await sized()
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

  await expect(shop.getByRole('heading', { name: /^Pedido P-\d{4}: falta pagar$/ })).toBeVisible()
  await expect(shop.getByText(/Frete R\$\s15,00 \(Entrega local\), chega em até 1 dia útil depois de enviado/)).toBeVisible()
  await expect(shop.getByText(/Sinal: R\$\s260,00/)).toBeVisible()
  await sized()
  const link = (await shop.getByText(/\/p\/\S+$/).textContent())?.trim() ?? ''
  expect(link).toContain('/p/')

  // The order is paid when it is made, through the fake Asaas; only then is it released to the store.
  expect(await payCheckout(shop, request)).toBe('Sinal recebido!')

  // Acompanhar pedido: the frete is in Pagamento, and there is no Envio before a package exists.
  await shop.goto(link)
  await expect(shop.getByText(/Frete R\$\s15,00 \(Entrega local\)/)).toBeVisible()
  await expect(shop.getByRole('heading', { name: 'Envio' })).toHaveCount(0)

  // The store types a code, as it would in Pedido › Informar código de rastreio.
  const orders = await api.send<{ items: { id: string }[] }>('GET', '/api/v1/admin/orders')
  const id = orders.items[0]?.id ?? ''
  expect(id, 'the client order is in Pedidos').not.toBe('')
  const order = await api.send<Version>('GET', `/api/v1/admin/orders/${id}`)
  await api.send('POST', `/api/v1/admin/orders/${id}/shipments`, { tracking: { carrier: 'correios', trackingCode: 'AA123456789BR' }, version: order.version })

  await shop.reload()
  await expect(shop.getByRole('heading', { name: 'Envio' })).toBeVisible()
  await expect(shop.getByText('Transportadora: Correios')).toBeVisible()
  await expect(shop.getByText('Código de rastreio: AA123456789BR')).toBeVisible()
  await expect(shop.getByRole('link', { name: 'Abrir site da transportadora' })).toHaveAttribute('href', /^https:\/\/\S+/)
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'Copiar código' }), shop.getByRole('link', { name: 'Abrir site da transportadora' }))
  await sized()

  // Nothing a client's browser received is internal.
  await shop.waitForLoadState('networkidle')
  expect(answers.join('\n')).not.toMatch(internal)
}
