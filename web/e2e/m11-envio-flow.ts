import { expect, type APIRequestContext, type Page } from '@playwright/test'

import { openPix, ownPaymentAddress, payCheckout, paymentBlock, payOnFake, takeOrders } from './m10-payments-support'
import { ownClientAddresses, publishStorePage, storeOrigin } from './m7-support'
import { apiSession, createStore, expectNoSideScroll, expectSheetFits, expectThumbSized, fillDocument, moveOrderTo, seedBoughtItem, signUp, unique, validCpf, type Api } from './support'

// The milestone 11 management flow (ADR 0038), shared by envio.spec.ts (desktop) and
// phone-envio.spec.ts (390 x 844) against the real stack with the fake Melhor Envio
// (`cmd/fakemelhorenvio`, compose profile `shipping`, MELHOR_ENVIO_ENABLED=true; see
// deploy/README.md): the Dono connects Melhor Envio, fills the sender, the Tabela de frete
// and "Peso e medidas"; a client quotes and places two orders on the store page, one with a
// Melhor Envio option and one with the store's own; "Calcular frete" in Novo pedido; the
// supplier's order goes in transit in Compras with a carrier and a code and is received; the Admin buys
// a label from the fake's balance and prints it; a signed webhook the fake posts hands the order over
// by itself; the client's link shows the code and the events. Everything a client's
// browser receives is checked for what it must never hold.

/** internal is what no answer to a client may hold (rule 7, ADR 0038). */
const internal = /labelCost|melhorEnvio|melhor_envio|Couros Silva|Estoque Sul|supplier|fornecedor|originDocument|"cost"|margin|margem/i

/** fakeUrl is the fake Melhor Envio as the test's own machine reaches it (E2E_FAKEME_URL), without a trailing slash. */
export const fakeUrl = (process.env.E2E_FAKEME_URL ?? '').replace(/\/$/, '')

/** EnvioFlow says how the flow checks the size: at phone width it also looks for sideways scroll and 48 px targets. */
export interface EnvioFlow {
  phone: boolean
}

interface OrderRow {
  id: string
  number: string
}

/** ownQuoteAddress makes the client's quote calls carry an address of their own, so the suite never shares the `store-freight` limit of one IP. */
async function ownQuoteAddress(page: Page): Promise<void> {
  const address = `198.18.${Math.floor(Math.random() * 256)}.${1 + Math.floor(Math.random() * 254)}`
  await page.route(/\/api\/v1\/store\/shipping\/quote$/, (route) => route.continue({ headers: { ...route.request().headers(), 'x-forwarded-for': address } }))
}

/** PlacedFromStore is what a client's order on the store page left behind. */
interface PlacedFromStore {
  number: string
  link: string
  /** freightLine is the "Frete (…)" line the page showed before placing. */
  freightLine: string
}

/**
 * placeStoreOrder is a client's order of one `item` on the store page: Calcular frete on the
 * item, Finalizar with the CEP the calculator kept, one option chosen by its `option` name,
 * and "Fazer pedido e pagar". It checks the sinal leaves the frete out. The order then waits for
 * its payment (ADR 0048), which `payOnline` makes.
 */
async function placeStoreOrder(shop: Page, slug: string, item: string, option: string, phone: boolean): Promise<PlacedFromStore> {
  const sized = async (): Promise<void> => {
    if (phone) await expectNoSideScroll(shop)
  }
  await shop.goto(`${storeOrigin(slug)}/monte`)
  await shop.getByRole('button', { name: item, exact: true }).click()
  const detail = shop.getByRole('dialog', { name: item })
  await expect(detail.getByRole('heading', { name: 'Calcular frete' })).toBeVisible()
  await detail.getByLabel('CEP').fill('69050-000')
  await detail.getByRole('button', { name: 'Calcular' }).click()
  await expect(detail.getByText('Entrega local')).toBeVisible()
  await expect(detail.getByText('Correios PAC')).toBeVisible()
  await expect(detail.getByText('Correios SEDEX')).toBeVisible()
  await expect(detail.getByText('O prazo da transportadora começa quando o pedido sai da loja.')).toBeVisible()
  await sized()
  await detail.getByRole('button', { name: 'Fechar' }).first().click()

  await shop.getByRole('button', { name: `Adicionar ${item}` }).click()
  await shop.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
  await shop.getByRole('button', { name: 'Continuar' }).click()
  await expect(shop.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
  await shop.getByLabel('Nome', { exact: true }).fill('Rafael Lima')
  await shop.getByLabel('WhatsApp').fill('(92) 99123-4567')
  await fillDocument(shop, validCpf)
  await shop.getByLabel('Entrega', { exact: true }).check()
  await expect(shop.getByLabel('CEP')).toHaveValue('69050-000')
  await shop.getByLabel('Rua').fill('Rua das Palmeiras')
  await shop.getByLabel('Cidade').fill('Manaus')
  await shop.getByLabel('UF').selectOption('AM')
  const radio = shop.getByRole('radio', { name: new RegExp(option) })
  await expect(radio).toBeVisible()
  if (phone) await expectThumbSized(48, radio)
  await radio.check()
  const freight = shop.getByText(new RegExp(`Frete \\(${option}\\): R\\$`))
  await expect(freight).toBeVisible()
  await expect(shop.getByText('O frete não entra no sinal.')).toBeVisible()
  await expect(shop.getByText('CPF de quem')).toHaveCount(0)
  await sized()
  const freightLine = (await freight.textContent())?.trim() ?? ''
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  const heading = shop.getByRole('heading', { name: /^Pedido P-\d{4}: falta pagar$/ })
  await expect(heading).toBeVisible()
  const number = /P-\d{4}/.exec((await heading.textContent()) ?? '')?.[0] ?? ''
  await sized()
  const link = (await shop.getByText(/\/p\/\S+$/).textContent())?.trim() ?? ''
  expect(link).toContain('/p/')
  return { number, link, freightLine }
}

/** orderIdOf finds an order of the store by its number, through the API. */
async function orderIdOf(api: Api, number: string): Promise<string> {
  const orders = await api.send<{ items: OrderRow[] }>('GET', '/api/v1/admin/orders')
  const found = orders.items.find((order) => order.number === number)
  expect(found, `${number} is in Pedidos`).toBeDefined()
  return found?.id ?? ''
}

/**
 * payOnline pays the sinal (the checkout the order waits for) or the saldo of a store page order
 * on its tracking link, by Pix through the fake Asaas: a store page order is paid only through
 * Asaas (ADR 0048), never recorded by hand.
 */
async function payOnline(shop: Page, request: APIRequestContext, link: string, kind: 'deposit' | 'balance'): Promise<void> {
  await shop.goto(link)
  if (kind === 'deposit') {
    expect(await payCheckout(shop, request)).toBe('Sinal recebido!')
    return
  }
  await ownPaymentAddress(shop)
  const block = paymentBlock(shop, 'Pedido confirmado!')
  await block.getByRole('button', { name: 'Pagar o pedido agora' }).click()
  await payOnFake(request, await openPix(shop, block))
  await expect(shop.getByRole('heading', { name: 'Pagamento recebido!' })).toBeVisible({ timeout: 60_000 })
}

/** connectMelhorEnvio walks "Conectar Melhor Envio" through the fake's authorize page and back, and returns the account's email. */
async function connectMelhorEnvio(admin: Page, phone: boolean): Promise<string> {
  await admin.goto('/configuracoes')
  const envio = admin.getByRole('region', { name: 'Envio' })
  await expect(envio.getByRole('heading', { name: 'Envio', level: 2 })).toBeVisible()
  await expect(envio.getByText('Nenhuma regra ainda.')).toBeVisible()
  const connect = envio.getByRole('button', { name: 'Conectar Melhor Envio' })
  if (phone) await expectThumbSized(48, connect)
  await connect.click()

  // The fake approves at once and sends the browser to the admin's callback, which lands back on the section.
  await expect(admin).toHaveURL(/\/configuracoes#envio$/)
  await expect(envio.getByRole('status').filter({ hasText: 'Melhor Envio conectado.' })).toBeVisible()
  const account = envio.getByText(/Conectado à conta \S+@fakemelhorenvio\.test/)
  await expect(account).toBeVisible()
  await expect(envio.getByText(/Saldo no Melhor Envio: R\$\s500,00/)).toBeVisible()
  if (phone) await expectNoSideScroll(admin)
  return /\S+@fakemelhorenvio\.test/.exec((await account.textContent()) ?? '')?.[0] ?? ''
}

/** fillSender saves "Endereço de envio" through the form: São Paulo, the origin of every quote. */
async function fillSender(admin: Page): Promise<void> {
  const envio = admin.getByRole('region', { name: 'Envio' })
  await envio.getByLabel('Nome de quem envia').fill('Oficina Frete')
  await envio.getByLabel('CPF ou CNPJ').fill('529.982.247-25')
  await envio.getByLabel('Telefone').fill('(11) 99123-4567')
  await envio.getByLabel('E-mail').fill('envio@oficinafrete.com.br')
  await envio.getByLabel('CEP', { exact: true }).fill('01310-100')
  await envio.getByLabel('Rua').fill('Avenida Paulista')
  await envio.getByLabel('Número').fill('1000')
  await envio.getByLabel('Bairro').fill('Bela Vista')
  await envio.getByLabel('Cidade').fill('São Paulo')
  await envio.getByLabel('UF', { exact: true }).selectOption('SP')
  await envio.getByRole('button', { name: 'Salvar', exact: true }).click()
  await expect(envio.getByText('Endereço de envio salvo.')).toBeVisible()
}

/** addLocalRule saves a Tabela de frete with one rule for all of Brazil: "Entrega local", R$ 15,00 in 1 day. */
async function addLocalRule(admin: Page): Promise<void> {
  const envio = admin.getByRole('region', { name: 'Envio' })
  await envio.getByRole('button', { name: 'Adicionar regra' }).click()
  // The first fieldset of the section is "Remuneração por postagem"; the rule rows sit in the "Tabela de frete" form.
  const rule = envio.locator('form').filter({ has: admin.getByRole('heading', { name: 'Tabela de frete' }) }).locator('fieldset').first()
  await rule.getByLabel('Nome da regra').fill('Entrega local')
  await rule.getByLabel('Região').selectOption('all')
  await rule.getByLabel('Frete', { exact: true }).fill('15')
  await rule.getByLabel('Prazo (dias úteis)').fill('1')
  await envio.getByRole('button', { name: 'Salvar tabela' }).click()
  await expect(envio.getByText('Tabela de frete salva.')).toBeVisible()
}

/** setPackage fills "Peso e medidas" of an item in Catálogo. */
async function setPackage(admin: Page, item: string, phone: boolean): Promise<void> {
  await admin.goto('/catalogo')
  await admin.getByRole('button', { name: item }).click()
  const drawer = admin.getByRole('dialog', { name: 'Editar item' })
  const box = drawer.getByRole('group', { name: 'Peso e medidas' })
  await box.getByLabel('Peso (g)').fill('1200')
  await drawer.getByRole('button', { name: 'Salvar' }).click()
  await expect(box).toContainText('Preencha peso, altura, largura e comprimento, ou deixe todos em branco.')
  await box.getByLabel('Altura (cm)').fill('20')
  await box.getByLabel('Largura (cm)').fill('30')
  await box.getByLabel('Comprimento (cm)').fill('40')
  if (phone) await expectThumbSized(48, box.getByLabel('Peso (g)'), box.getByLabel('Comprimento (cm)'))
  await drawer.getByRole('button', { name: 'Salvar' }).click()
  await expect(drawer).toBeHidden()
  await admin.getByRole('button', { name: item }).click()
  await expect(admin.getByRole('dialog', { name: 'Editar item' }).getByRole('group', { name: 'Peso e medidas' }).getByLabel('Peso (g)')).toHaveValue('1200')
  await admin.getByRole('dialog', { name: 'Editar item' }).getByRole('button', { name: /Cancelar|Fechar/ }).first().click()
}

/** newOrderWithFreight makes a draft in Novo pedido with "Calcular frete" for a customer's saved address. */
async function newOrderWithFreight(admin: Page, customer: string, item: string, phone: boolean): Promise<void> {
  await admin.goto('/pedidos/novo')
  await admin.getByLabel('Buscar cliente').fill(customer.slice(0, 5))
  await admin.getByRole('button', { name: new RegExp(customer) }).click()
  await admin.getByRole('button', { name: 'Adicionar item' }).click()
  await admin.getByRole('dialog').getByRole('button', { name: new RegExp(item) }).click()
  await admin.getByLabel('Entrega', { exact: true }).check()
  await admin.getByLabel('Endereço').selectOption({ label: 'Casa: Rua das Palmeiras, 120' })
  const calculate = admin.getByRole('button', { name: 'Calcular frete' })
  if (phone) await expectThumbSized(48, calculate)
  await calculate.click()
  const options = admin.getByRole('group', { name: 'Calcular frete' }).locator('label.option')
  await expect(options.first()).toBeVisible()
  await expect(options.filter({ hasText: 'Entrega local' })).toHaveCount(1)
  await expect(options.filter({ hasText: 'Correios PAC' })).toHaveCount(1)
  if (phone) await expectNoSideScroll(admin)
  await options.filter({ hasText: 'Correios PAC' }).getByRole('radio').check()
  await expect(admin.getByText('Frete por Correios PAC')).toBeVisible()
  await expect(admin.getByText('O frete não entra no sinal.')).toBeVisible()
  await admin.getByRole('button', { name: 'Salvar rascunho' }).click()
  await expect(admin.getByRole('status').filter({ hasText: /Pedido P-\d{4} criado\./ })).toBeVisible()
}

/** buyAndPrint buys the order's label from the fake's balance, prints it and returns the fake's id of the label. */
async function buyAndPrint(admin: Page, phone: boolean): Promise<string> {
  const envio = admin.getByRole('region', { name: 'Envio' })
  await expect(envio.getByText(/Frete: Correios SEDEX/)).toBeVisible()
  const open = envio.getByRole('button', { name: 'Comprar etiqueta' })
  if (phone) await expectThumbSized(48, open)
  await open.click()
  const dialog = phone ? await expectSheetFits(admin, 'Comprar etiqueta', ['Comprar etiqueta']) : admin.getByRole('dialog', { name: 'Comprar etiqueta' })
  await expect(dialog.getByText('O valor sai do saldo da loja no Melhor Envio.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Comprar etiqueta' }).click()
  await expect(dialog.getByText('Etiqueta comprada. Imprima e cole no pacote.')).toBeVisible()
  const popup = admin.waitForEvent('popup')
  await dialog.getByRole('button', { name: 'Imprimir etiqueta' }).click()
  // The label is a PDF the fake serves, which a headless tab never reports as a page: the address is the link the panel keeps.
  await popup
  const labelUrl = (await admin.getByRole('link', { name: 'Abrir a etiqueta' }).getAttribute('href')) ?? ''
  expect(labelUrl).toContain(new URL(fakeUrl).host)
  const id = /\/labels\/([^/,.]+)\.pdf/.exec(labelUrl)?.[1] ?? ''
  expect(id, `the label's address names the fake's order: ${labelUrl}`).not.toBe('')
  await dialog.getByRole('button', { name: 'Fechar' }).click()
  await expect(envio.getByText('Etiqueta pronta para imprimir')).toBeVisible()
  await expect(envio.getByRole('button', { name: 'Comprar etiqueta' })).toHaveCount(0)
  await expect(envio.getByText(/Custo da etiqueta: R\$/)).toBeVisible()
  if (phone) await expectNoSideScroll(admin)
  return id
}

/** playEvent posts a signed webhook the way Melhor Envio would, through the fake's /dev page. */
async function playEvent(request: APIRequestContext, labelId: string, event: string, code: string): Promise<void> {
  const response = await request.post(`${fakeUrl}/dev/orders/${labelId}/event?event=${event}&code=${code}`, { headers: { accept: 'application/json' } })
  expect(response.status(), `fake ${event}: ${await response.text()}`).toBe(200)
  expect(((await response.json()) as { delivered: boolean }).delivered, 'the API accepted the signed webhook').toBe(true)
}

/**
 * runEnvioFlow runs the whole flow on `admin`, an admin page of the stack at the size under
 * test, with the store page opened in the same browser context.
 */
export async function runEnvioFlow(admin: Page, request: APIRequestContext, { phone }: EnvioFlow): Promise<void> {
  const owner = unique(phone ? 'foneenvio' : 'envio')
  await signUp(admin, 'Elisa Prado', owner.email)
  await createStore(admin, 'Oficina Frete', owner.slug)
  const api = await apiSession(request, owner.email)

  // A made-to-order item: the sale is bought from a supplier in Compras, so the flow also covers the
  // supplier's carrier and code. (The system's hand-over consuming a stock item is covered by the backend's
  // integration test TestSystem_CarrierHandoverConsumesTheReservedStock.)
  const bought = await seedBoughtItem(api)
  await publishStorePage(api, 'Escapamentos e filtros')
  await takeOrders(api, request, owner)
  await api.send('POST', '/api/v1/admin/customers', {
    name: 'Joana Pereira',
    phone: '5592991230000',
    document: { kind: 'cpf', value: '52998224725' },
    addresses: [{ label: 'Casa', cep: '69057000', street: 'Rua das Palmeiras', number: '120', city: 'Manaus', state: 'AM' }],
  })

  // Configurações › Envio: connect, the sender and the Tabela de frete; Catálogo: Peso e medidas.
  const email = await connectMelhorEnvio(admin, phone)
  await fillSender(admin)
  await addLocalRule(admin)
  if (phone) await expectNoSideScroll(admin)
  await admin.reload()
  await expect(admin.getByRole('region', { name: 'Envio' }).getByText(`Conectado à conta ${email}`)).toBeVisible()
  await expect(admin.getByRole('region', { name: 'Envio' }).getByRole('group', { name: 'Entrega local' })).toBeVisible()
  await setPackage(admin, bought.item, phone)

  // The store page: a Melhor Envio option, then the store's own, each outside the sinal.
  const shop = await admin.context().newPage()
  await ownClientAddresses(shop)
  await ownQuoteAddress(shop)
  const answers: string[] = []
  shop.on('response', (response) => {
    if (!/\/api\/v1\/(store|me)\//.test(response.url())) return
    void response.text().then((text) => answers.push(text), () => undefined)
  })
  const carrierOrder = await placeStoreOrder(shop, owner.slug, bought.item, 'Correios SEDEX', phone)
  const localOrder = await placeStoreOrder(shop, owner.slug, bought.item, 'Entrega local', phone)
  expect(localOrder.freightLine).toMatch(/R\$\s15,00/)
  // The orders wait for their sinal, which the client pays through Asaas; the store sees an order once it is paid. The
  // carrier order first: only its item is bought in Compras below.
  await payOnline(shop, request, carrierOrder.link, 'deposit')

  // "Calcular frete" in Novo pedido, with a Melhor Envio option kept in the draft.
  await newOrderWithFreight(admin, 'Joana', bought.item, phone)

  // The carrier order: Compras (in transit with a carrier and a code, received), the saldo through Asaas, Pronto, Comprar etiqueta, Imprimir.
  const id = await orderIdOf(api, carrierOrder.number)
  await buyInTransitAndReceive(admin, bought.supplier, bought.item, phone)
  await payOnline(shop, request, carrierOrder.link, 'balance')
  // The other order's sinal is paid only now, so Compras above held one line.
  await payOnline(shop, request, localOrder.link, 'deposit')
  // The store's own option has no label: the order says so, and a code can still be typed.
  const localId = await orderIdOf(api, localOrder.number)
  await admin.goto(`/pedidos/${localId}`)
  const localEnvio = admin.getByRole('region', { name: 'Envio' })
  await expect(localEnvio.getByText(/Frete: Entrega local/)).toBeVisible()
  // "Comprar etiqueta" waits for Pronto first; the store's own option can never buy one, which the page says once the order is ready.
  await expect(localEnvio.getByRole('button', { name: 'Comprar etiqueta' })).toBeDisabled()
  await expect(localEnvio.getByRole('button', { name: 'Informar código de rastreio' })).toBeVisible()

  await admin.goto(`/pedidos/${id}`)
  await expect(admin.getByRole('heading', { name: `Pedido ${carrierOrder.number}` })).toBeVisible()
  await expect(admin.getByRole('region', { name: 'Envio' }).getByRole('button', { name: 'Comprar etiqueta' })).toBeDisabled()
  await expect(admin.getByText('A etiqueta pode ser comprada quando o pedido estiver pronto.')).toBeVisible()
  await moveOrderTo(admin, 'Pronto')
  await expect(admin.getByRole('region', { name: 'Envio' }).getByRole('button', { name: 'Comprar etiqueta' })).toBeEnabled()
  const labelId = await buyAndPrint(admin, phone)

  // The balance on Configurações went down by the label's price.
  await admin.goto('/configuracoes')
  await expect(admin.getByRole('region', { name: 'Envio' }).getByText(/Saldo no Melhor Envio: R\$\s(4\d\d|3\d\d),\d\d/)).toBeVisible()

  // A signed webhook says the label was posted: the worker applies it and the order goes to Enviado, moved by the system (ADR 0041).
  const trackingCode = 'AA123456789BR'
  await playEvent(request, labelId, 'posted', trackingCode)
  await admin.goto(`/pedidos/${id}`)
  await expect(async () => {
    await admin.reload()
    await expect(admin.getByRole('region', { name: 'Envio' }).getByText(trackingCode).first()).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: 45_000 })
  await expect(admin.getByRole('region', { name: 'Envio' }).getByText('Postado', { exact: false }).first()).toBeVisible()
  // The event is applied first and the move to Enviado follows on the next round of the relay.
  await expect(async () => {
    await admin.reload()
    await admin.getByRole('button', { name: 'Histórico', exact: true }).click()
    await expect(admin.getByText(/O sistema moveu para Enviado: postado pela transportadora \(Correios AA123456789BR\)/)).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: 45_000 })
  await expect(admin.getByText('Enviado', { exact: true }).first()).toBeVisible()
  if (phone) await expectNoSideScroll(admin)

  // The client's link: the carrier, the code and the events, and nothing internal.
  await shop.goto(carrierOrder.link)
  await expect(shop.getByRole('heading', { name: 'Envio' })).toBeVisible()
  await expect(shop.getByText('Transportadora: Correios')).toBeVisible()
  await expect(shop.getByText(`Código de rastreio: ${trackingCode}`)).toBeVisible()
  await expect(shop.getByText(/Postado em/)).toBeVisible()
  await expect(shop.getByRole('link', { name: 'Abrir site da transportadora' })).toHaveAttribute('href', /^https:\/\/\S+/)
  if (phone) await expectNoSideScroll(shop)
  await playEvent(request, labelId, 'delivered', trackingCode)
  await expect(async () => {
    await shop.reload()
    await expect(shop.getByText(/Entregue em/)).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: 45_000 })
  // The delivered event hands the order over, as the system, once the next round of the relay applies it (ADR 0041).
  await expect(async () => {
    await admin.goto(`/pedidos/${id}`)
    await admin.getByRole('button', { name: 'Histórico', exact: true }).click()
    await expect(admin.getByText('O sistema moveu para Entregue: entregue pela transportadora')).toBeVisible({ timeout: 2_000 })
  }).toPass({ timeout: 45_000 })
  if (phone) await expectNoSideScroll(shop)
  await shop.waitForLoadState('networkidle')
  expect(answers.join('\n')).not.toMatch(internal)
}

/** buyInTransitAndReceive buys the item from its supplier in Compras, marks the supplier's order in transit with a carrier and a code, and receives it. */
async function buyInTransitAndReceive(admin: Page, supplier: string, item: string, phone: boolean): Promise<void> {
  await admin.goto('/compras')
  const card = admin.getByRole('article', { name: supplier })
  await expect(card.getByRole('checkbox', { name: `1× ${item}` })).toBeChecked()
  await card.getByRole('button', { name: 'Enviar pelo WhatsApp' }).click()
  await expect(admin.getByRole('status').filter({ hasText: /Pedido de compra C-\d{4} criado\./ })).toBeVisible()
  await admin.getByRole('link', { name: 'Ver pedido de compra' }).click()
  await admin.getByRole('button', { name: 'Marcar como em trânsito' }).click()
  const sheet = phone ? await expectSheetFits(admin, 'Marcar como em trânsito', ['Marcar como em trânsito', 'Voltar']) : admin.getByRole('dialog', { name: 'Marcar como em trânsito' })
  if (phone) await expectThumbSized(48, sheet.getByLabel('Transportadora'), sheet.getByLabel('Código de rastreio'))
  await sheet.getByLabel('Transportadora').selectOption('correios')
  await sheet.getByLabel('Código de rastreio').fill('BB987654321BR')
  await sheet.getByRole('button', { name: 'Marcar como em trânsito' }).click()
  await expect(admin.getByRole('status').filter({ hasText: 'Itens em trânsito.' })).toBeVisible()
  await expect(admin.getByText('Código de rastreio: BB987654321BR (Correios)')).toBeVisible()
  if (phone) await expectNoSideScroll(admin)
  await admin.goto('/compras?tab=enviadas')
  await expect(admin.getByText('Correios: BB987654321BR')).toBeVisible()
  if (phone) await expectNoSideScroll(admin)
  await admin.getByRole('link', { name: /^C-\d{4}$/ }).first().click()
  await admin.getByRole('link', { name: 'Receber itens' }).click()
  await admin.getByRole('button', { name: `Tudo certo: ${item}` }).click()
  await admin.getByRole('button', { name: 'Salvar recebimento' }).click()
  await expect(admin.getByText('Recebimento salvo.')).toBeVisible()
}
