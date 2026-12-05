import { expect, type APIRequestContext, type Locator, type Page } from '@playwright/test'

import { placeStoreOrder, statusAfterDeposit } from './m8-support'
import { ownClientAddresses, stackPort, storeOrigin } from './m7-support'
import { fillDocument, openedLink, validCpf, watchWhatsapp, type Api } from './support'
import { approveOnFake, orderId, openPix, ownPaymentAddress, payCheckout, payOnFake, paymentBlock, paymentStore, shot, testCpf, type Size } from './m10-payments-support'

// The milestone 10 flows (ADR 0039), shared by payments.spec.ts (desktop) and
// phone-payments.spec.ts (390 x 844): the real stack against the fake Asaas.
// Each flow makes a store of its own, so they run in parallel.

const client = { name: 'Rafael Lima', phone: '92991234567' }

/**
 * accountFlow is scenario (a): the Dono opens Configurações › Pagamento, reads
 * the terms, fills "Dados da conta" and creates the account ("Envie os
 * documentos"); Asaas approves it (the fake); "Atualizar situação" reads
 * "Aprovada"; then "O cliente paga" for installments. The store page then
 * shows the card line for the client paying.
 */
export async function accountFlow(admin: Page, request: APIRequestContext, size: Size): Promise<void> {
  const store = await paymentStore(admin, request, size === 'phone' ? 'fonepag' : 'pagamento', null)
  await admin.goto('/configuracoes')
  const section = admin.getByRole('region', { name: 'Pagamento' })
  await expect(section.getByText('Receba Pix e cartão pela página da loja e por link de pagamento. O dinheiro cai na conta da loja no Asaas.')).toBeVisible()
  await section.scrollIntoViewIfNeeded()
  await shot(admin, size, 'pagamento-sem-conta')
  await section.getByRole('button', { name: 'Receber pelo Asaas' }).click()

  await section.getByLabel('Li e aceito os termos').check()
  await section.getByLabel('Nome ou razão social').fill('Elisa Prado')
  await section.getByLabel('E-mail').fill(`asaas-${store.owner.slug}@e2e.test`)
  await section.getByLabel('CPF', { exact: true }).fill(testCpf)
  await section.getByLabel('Data de nascimento').fill('1985-03-04')
  await section.getByLabel('Celular').fill('(92) 99123-4567')
  await section.getByLabel('CEP').fill('69005-010')
  await section.getByLabel('Rua').fill('Rua das Flores')
  await section.getByLabel('Número').fill('10')
  await section.getByLabel('Bairro').fill('Centro')
  await section.getByLabel('Renda ou faturamento mensal').fill('5.000,00')
  await shot(admin, size, 'pagamento-formulario')
  await section.getByRole('button', { name: 'Criar conta no Asaas' }).click()

  await expect(section.getByText('Envie os documentos', { exact: true })).toBeVisible()
  await expect(section.getByRole('link', { name: 'Abrir o Asaas' })).toBeVisible()
  await approveOnFake(request, store.owner.slug)
  // The webhook may land first; "Atualizar situação" reads it from Asaas either way.
  await section.getByRole('button', { name: 'Atualizar situação' }).click()
  await expect(section.getByText('Aprovada', { exact: true })).toBeVisible()
  await expect(section.getByText('A loja recebe pagamentos online.')).toBeVisible()

  const clientPays = section.getByLabel('O cliente paga (o valor da parcela aumenta)')
  await clientPays.check()
  await expect(clientPays).toBeChecked()
  await expect(section.getByText('Vale para o cartão em até 12x. Pix não tem acréscimo. O cartão à vista só tem acréscimo quando o cliente paga a antecipação.')).toBeVisible()
  await shot(admin, size, 'pagamento-aprovada')

  // After a reload the choice is the saved one.
  await admin.reload()
  await expect(admin.getByRole('region', { name: 'Pagamento' }).getByLabel('O cliente paga (o valor da parcela aumenta)')).toBeChecked()

  // The store page's price line for the client paying: the count only (ADR 0039, Step 10.10, price display).
  const shop = await admin.context().newPage()
  await ownPaymentAddress(shop)
  await shop.goto(`${storeOrigin(store.owner.slug)}/?secao=kits`)
  await expect(shop.getByText('ou até 12x no cartão').first()).toBeVisible()
  await shot(shop, size, 'loja-parcelas-cliente-paga')
  await store.api.send('PUT', '/api/v1/admin/payments/account/installment-cost', { installmentCost: 'store' })
  await shop.reload()
  // R$ 520,00 in 12 installments of R$ 43,33 with the store paying.
  await expect(shop.getByText('ou 12x de R$ 43,33 sem juros').first()).toBeVisible()
  await shot(shop, size, 'loja-parcelas-loja-paga')
  await shop.close()
}

/**
 * pixFlow is scenarios (b), (d) and (e): a store page order pays its sinal by
 * Pix; staff charge the saldo through a Cobrança, sent by WhatsApp, which the
 * client pays on the tracking page; Hoje and Financeiro show "Pix (Asaas)";
 * the Dono refunds part of one Pix payment and all of the other.
 */
export async function pixFlow(admin: Page, request: APIRequestContext, size: Size): Promise<void> {
  const store = await paymentStore(admin, request, size === 'phone' ? 'fonepix' : 'pix', 'store')
  const shop = await admin.context().newPage()
  await ownPaymentAddress(shop)
  const order = await placeStoreOrder(shop, store.owner.slug, client)

  // (b) Pedido feito asks for the sinal by Pix and card, and shows no PIX key (ADR 0048).
  await expect(shop.getByRole('heading', { name: `Pedido ${order.number}: falta pagar` })).toBeVisible()
  await expect(shop.getByText('Sinal: R$ 260,00')).toBeVisible()
  const block = paymentBlock(shop, 'Forma de pagamento')
  await expect(block).toBeVisible()
  await expect(block.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
  await expect(block.getByRole('button', { name: 'Pagar com cartão' })).toBeVisible()
  await expect(shop.getByText('Chave PIX')).toHaveCount(0)
  await shot(shop, size, 'pedido-feito-pagamento')
  const sinal = await openPix(shop, block)
  await shot(shop, size, 'pedido-feito-pix')
  await payOnFake(request, sinal)
  await expect(shop.getByRole('heading', { name: 'Sinal recebido!' })).toBeVisible({ timeout: 60_000 })
  await shot(shop, size, 'pedido-feito-sinal-recebido')

  const id = await orderId(store.api, order.number)
  const next = await statusAfterDeposit(store.api)
  await admin.goto(`/pedidos/${id}`)
  const payments = admin.getByRole('region', { name: 'Pagamentos' })
  await expect(payments.getByText('Pix (Asaas)')).toBeVisible()
  await expect(admin.getByText(next.label, { exact: true }).filter({ visible: true }).first()).toBeVisible()
  await admin.getByRole('button', { name: 'Histórico' }).click()
  await expect(admin.getByText('O sistema registrou o sinal de R$ 260,00 (Pix, Asaas)')).toBeVisible()
  await shot(admin, size, 'pedido-sinal-pix')

  // (d) The saldo by a staff Cobrança, sent by WhatsApp: the message carries a new tracking link.
  const whatsapp = await watchWhatsapp(admin)
  await admin.reload()
  const charges = admin.getByRole('region', { name: 'Cobranças' })
  await charges.getByRole('button', { name: 'Cobrar pelo Asaas' }).click()
  const dialog = admin.getByRole('dialog', { name: 'Cobrar pelo Asaas' })
  await dialog.getByLabel('Saldo: R$ 260,00').check()
  await expect(dialog.getByText('O link vale por 3 dias.')).toBeVisible()
  await shot(admin, size, 'pedido-cobrar', { name: 'Cobrar pelo Asaas', buttons: ['Criar cobrança', 'Voltar'] })
  await dialog.getByRole('button', { name: 'Criar cobrança' }).click()
  await expect(dialog.getByText('Cobrança criada.')).toBeVisible()
  await shot(admin, size, 'pedido-cobranca-criada', { name: 'Cobrar pelo Asaas', buttons: ['Enviar pelo WhatsApp', 'Fechar'] })
  await dialog.getByRole('button', { name: 'Enviar pelo WhatsApp' }).click()
  await expect(dialog).toBeHidden()
  const sent = await openedLink(whatsapp, 0)
  expect(sent).toMatch(/^https:\/\/wa\.me\/5592991234567\?text=/)
  const text = new URL(sent).searchParams.get('text') ?? ''
  expect(text).toContain(`Você pode pagar o saldo do pedido ${order.number}, R$ 260,00, por Pix ou cartão neste link:`)
  const link = /http\S+\/p\/\S+/.exec(text)?.[0] ?? ''
  expect(link, 'the tracking link in the message').not.toBe('')
  await expect(charges.getByText('Aberta')).toBeVisible()
  await expect(charges.getByText('Elisa Prado criou uma cobrança de R$ 260,00')).toBeVisible()
  await shot(admin, size, 'pedido-cobrancas')

  // The client pays it on the tracking page the message links to.
  await shop.goto(link)
  const asked = paymentBlock(shop, 'A loja pediu o pagamento do saldo: R$ 260,00')
  await expect(asked).toBeVisible()
  await shot(shop, size, 'acompanhar-cobranca')
  const saldo = await openPix(shop, asked)
  await payOnFake(request, saldo)
  await expect(shop.getByRole('heading', { name: 'Pagamento recebido!' })).toBeVisible({ timeout: 60_000 })
  await shot(shop, size, 'acompanhar-pagamento-recebido')

  // Both payments are "Pix (Asaas)" on the order, and Financeiro counts R$ 520,00 under it.
  await reloadUntil(admin, () => expect(payments.getByText('Pix (Asaas)')).toHaveCount(2))
  await expect(charges.getByText('Paga', { exact: true })).toHaveCount(2)
  const received = await financeiro(admin)
  await expect(received.getByText('R$ 520,00').first()).toBeVisible()
  await expect(received.getByRole('row', { name: 'Pix (Asaas) R$ 520,00' })).toBeVisible()
  await shot(admin, size, 'financeiro-pix-asaas')

  // (e) The Dono gives back part of the sinal, then the whole saldo.
  await admin.goto(`/pedidos/${id}`)
  const sinalRow = payments.getByRole('row').filter({ hasText: 'Sinal' }).filter({ hasText: 'Pix (Asaas)' })
  await sinalRow.getByRole('button', { name: 'Devolver pelo Asaas o pagamento de R$ 260,00' }).click()
  const refund = admin.getByRole('dialog', { name: 'Devolver pelo Asaas' })
  await expect(refund.getByLabel('Valor')).toHaveValue('260,00')
  await expect(refund.getByText('Até R$ 260,00.')).toBeVisible()
  await refund.getByLabel('Valor').fill('100,00')
  await expect(refund.getByText('Devolução parcial: o pagamento passa a contar R$ 160,00.')).toBeVisible()
  await shot(admin, size, 'pedido-devolver-parcial', { name: 'Devolver pelo Asaas', buttons: ['Devolver', 'Voltar'] })
  await refund.getByRole('button', { name: 'Devolver' }).click()
  await expect(admin.getByText('Devolução pedida ao Asaas.')).toBeVisible()
  await reloadUntil(admin, () => expect(sinalRow.getByText('Devolvido R$ 100,00')).toBeVisible())
  await shot(admin, size, 'pedido-devolvido-parcial')

  const saldoRow = payments.getByRole('row').filter({ hasText: 'Saldo' }).filter({ hasText: 'Pix (Asaas)' })
  await saldoRow.getByRole('button', { name: 'Devolver pelo Asaas o pagamento de R$ 260,00' }).click()
  await expect(refund.getByText('Devolução total: o pagamento é anulado quando o Asaas confirmar.')).toBeVisible()
  await refund.getByRole('button', { name: 'Devolver' }).click()
  await expect(admin.getByText('Devolução pedida ao Asaas.')).toBeVisible()
  await reloadUntil(admin, () => expect(saldoRow.getByText('Anulado')).toBeVisible())
  await expect(saldoRow.getByRole('button', { name: /^Devolver pelo Asaas/ })).toHaveCount(0)
  await shot(admin, size, 'pedido-devolvido-total')

  // Financeiro now counts what the payments still hold: R$ 160,00.
  const after = await financeiro(admin)
  await expect(after.getByRole('row', { name: 'Pix (Asaas) R$ 160,00' })).toBeVisible()
  await shot(admin, size, 'financeiro-apos-devolucao')
}

/**
 * reloadUntil reloads `page` until `check` passes: what the worker writes
 * (a payment, a refund Asaas confirmed) reaches a screen at its next read.
 */
async function reloadUntil(page: Page, check: () => Promise<void>): Promise<void> {
  await expect(async () => {
    await page.reload()
    await check()
  }).toPass({ timeout: 60_000, intervals: [1_000, 2_000, 3_000] })
}

/** financeiro opens Financeiro and returns its "Recebido no período". */
async function financeiro(page: Page): Promise<Locator> {
  await page.goto('/financeiro')
  const received = page.getByRole('region', { name: 'Recebido no período' })
  await expect(received).toBeVisible()
  return received
}

interface InstallmentLine {
  count: number
  installment: { cents: number }
  total: { cents: number }
  cardSurcharge: { cents: number }
}

/** brl writes cents as the page does, "R$ 1.234,56". */
function brl(cents: number): string {
  return new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' }).format(cents / 100).replace(/\u00a0/g, ' ')
}

/**
 * cardFlow is scenario (c): with the client paying the card cost, a store
 * page order pays its sinal by card in 3x. The lines are the API's; the
 * client goes to the fake's invoice page, pays, and comes back to the
 * tracking page, which shows the sinal received; the admin shows the card in
 * 3x and the "Acréscimo do cartão".
 */
export async function cardFlow(admin: Page, request: APIRequestContext, size: Size): Promise<void> {
  const store = await paymentStore(admin, request, size === 'phone' ? 'fonecard' : 'cartao', 'client')
  const shop = await admin.context().newPage()
  await ownPaymentAddress(shop)
  const order = await placeStoreOrder(shop, store.owner.slug, client)

  // The lines the API offers for R$ 260,00, read as the page reads them.
  const token = new URL(order.trackingLink).pathname.split('/').pop() ?? ''
  const answer = await request.get(`http://127.0.0.1:${stackPort()}/api/v1/store/track/${token}/payment`, { headers: { host: `${store.owner.slug}.localhost:${stackPort()}` } })
  expect(answer.status(), 'the payment block from the API').toBe(200)
  const { installments, clientPaysInterest } = (await answer.json()) as { installments: InstallmentLine[]; clientPaysInterest: boolean }
  expect(clientPaysInterest).toBe(true)
  const three = installments.find((line) => line.count === 3)
  expect(three, 'a 3x line').toBeDefined()
  if (three === undefined) return
  expect(three.cardSurcharge.cents, 'the client pays the card cost').toBeGreaterThan(0)

  const block = paymentBlock(shop, 'Forma de pagamento')
  await block.getByRole('button', { name: 'Pagar com cartão' }).click()
  await expect(block.getByRole('group', { name: 'Em quantas vezes?' })).toBeVisible()
  await expect(block.getByLabel('1x de R$ 260,00')).toBeVisible()
  const threeWords = `3x de ${brl(three.installment.cents)} (total ${brl(three.total.cents)})`
  await block.getByLabel(threeWords).check()
  await block.getByLabel('Nome de quem paga').fill('Rafael Lima')
  // Unchecked, the payer's own CPF comes back and works as before (ADR 0042); the Pix flow uses the order's document.
  await block.getByLabel('Usar o CPF/CNPJ informado no pedido').uncheck()
  await block.getByLabel('CPF de quem paga').fill(testCpf)
  await shot(shop, size, 'cartao-parcelas')
  await block.getByRole('button', { name: 'Continuar para o pagamento' }).click()

  // The fake's invoice page stands in for Asaas's, then sends the client back to the tracking page.
  await expect(shop).toHaveURL(/^https:\/\/localhost:\d+\/i\/pay_/)
  await expect(shop.getByText(`${brl(three.total.cents)} em 3 parcelas`)).toBeVisible()
  await shop.getByRole('button', { name: 'Pagar com cartão (fake)' }).click()
  await expect(shop).toHaveURL(new RegExp(`/p/${token}`))
  await expect(shop.getByRole('heading', { name: 'Sinal recebido!' })).toBeVisible({ timeout: 60_000 })
  await shot(shop, size, 'cartao-sinal-recebido')

  const id = await orderId(store.api, order.number)
  await admin.goto(`/pedidos/${id}`)
  const payments = admin.getByRole('region', { name: 'Pagamentos' })
  await reloadUntil(admin, () => expect(payments.getByText('Cartão de crédito (Asaas) 3x')).toBeVisible())
  await expect(payments.getByText(`Acréscimo do cartão: ${brl(three.cardSurcharge.cents)}`)).toBeVisible()
  await admin.getByRole('button', { name: 'Histórico' }).click()
  await expect(admin.getByText('O sistema registrou o sinal de R$ 260,00 (Cartão de crédito, Asaas, 3x)')).toBeVisible()
  await shot(admin, size, 'pedido-cartao-3x')

  // Financeiro: "Cartão (Asaas)" counts the sinal; the surcharge is apart.
  const received = await financeiro(admin)
  await expect(received.getByRole('row', { name: 'Cartão (Asaas) R$ 260,00' })).toBeVisible()
  await expect(received.getByText(brl(three.cardSurcharge.cents))).toBeVisible()
  await shot(admin, size, 'financeiro-cartao')
}

interface CatalogItemView {
  id: string
  name: string
  description: string
  categoryId: string | null
  sourcingMode: string
  price: { cents: number } | null
  mainSupplier: { supplierId: string; leadDays: number } | null
  attributeValueIds: string[]
  published: boolean
  version: number
}

/** setAsksDeposit turns the item's "Pede sinal" on or off through the API (Catálogo has its own UI flow), keeping the rest as stored. */
async function setAsksDeposit(api: Api, name: string, asksDeposit: boolean): Promise<void> {
  const list = await api.send<{ items: { id: string; name: string }[] }>('GET', '/api/v1/admin/catalog/items')
  const id = list.items.find((item) => item.name === name)?.id
  expect(id, `the item ${name}`).toBeDefined()
  const item = await api.send<CatalogItemView>('GET', `/api/v1/admin/catalog/items/${id ?? ''}`)
  await api.send('PUT', `/api/v1/admin/catalog/items/${item.id}`, {
    name: item.name,
    description: item.description,
    categoryId: item.categoryId,
    sourcingMode: item.sourcingMode,
    priceCents: item.price?.cents ?? 0,
    mainSupplier: item.mainSupplier === null ? null : { supplierId: item.mainSupplier.supplierId, leadDays: item.mainSupplier.leadDays },
    attributeValueIds: item.attributeValueIds,
    options: [],
    published: item.published,
    asksDeposit,
    version: item.version,
  })
}

/**
 * orderLoose orders loose items from Monte o seu, checks what the quote asks
 * to pay now ("Pedido todo, com o frete" with `whole`, else the sinal's
 * percent), and returns the order's number and tracking link from Pedido
 * feito, where it waits for its payment (ADR 0048).
 */
async function orderLoose(shop: Page, slug: string, names: string[], whole: boolean, size: Size, label: string): Promise<{ number: string; trackingLink: string }> {
  await shop.goto(`${storeOrigin(slug)}/monte`)
  await expect(shop.getByRole('heading', { name: 'Monte o seu' })).toBeVisible()
  for (const name of names) await shop.getByRole('button', { name: `Adicionar ${name}` }).click()
  const bar = shop.getByRole('complementary', { name: 'Resumo do pedido' })
  await expect(bar).toContainText(new RegExp(`^${names.length} `))
  await bar.getByRole('button', { name: 'Ver pedido' }).click()
  await expect(shop.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
  await expect(shop.getByText('Pagar agora')).toBeVisible()
  if (whole) await expect(shop.getByText('Pedido todo, com o frete')).toBeVisible()
  else await expect(shop.getByText('Sinal (50%)')).toBeVisible()
  await shot(shop, size, `${label}-resumo`)
  await shop.getByRole('button', { name: 'Continuar' }).click()
  await expect(shop.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
  await shop.getByLabel('Nome', { exact: true }).fill(client.name)
  await shop.getByLabel('WhatsApp').fill(client.phone)
  await fillDocument(shop, validCpf)
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
  const heading = shop.getByRole('heading', { name: /^Pedido P-\d{4}: falta pagar$/ })
  await expect(heading).toBeVisible()
  const number = /P-\d{4}/.exec(await heading.innerText())?.[0] ?? ''
  const trackingLink = (await shop.getByText(/\/p\/\S+$/).textContent())?.trim() ?? ''
  return { number, trackingLink }
}

/**
 * expectPaidAndReleased waits until the order paid at checkout is released:
 * it moved to the status after the sinal and Histórico says what the system
 * recorded (`recorded`, "O sistema registrou o ...").
 */
async function expectPaidAndReleased(admin: Page, api: Api, number: string, recorded: string): Promise<void> {
  const next = await statusAfterDeposit(api)
  await admin.goto(`/pedidos/${await orderId(api, number)}`)
  await reloadUntil(admin, async () => {
    await admin.getByRole('button', { name: 'Histórico' }).click()
    await expect(admin.getByText(recorded)).toBeVisible({ timeout: 2_000 })
  })
  await expect(admin.getByText(next.label, { exact: true }).filter({ visible: true }).first()).toBeVisible()
}

/**
 * optionalSinalFlow is scenario (f): "Pedir sinal" off in Configurações, a
 * store page order asks for the whole order at checkout and is released once
 * it is paid (ADR 0048); back on; then "Pede sinal" off on one item: a cart of
 * only that item asks for the whole order, a cart mixing it with an item that
 * asks asks for the sinal.
 */
export async function optionalSinalFlow(admin: Page, request: APIRequestContext, size: Size): Promise<void> {
  const store = await paymentStore(admin, request, size === 'phone' ? 'fonesinal' : 'semsinal', 'store')
  const shop = await admin.context().newPage()
  await ownPaymentAddress(shop)
  await ownClientAddresses(shop)

  // "Pedir sinal" off, with its question, then Salvar.
  await admin.goto('/configuracoes')
  const askSwitch = admin.getByRole('switch', { name: 'Pedir sinal' })
  await expect(askSwitch).toBeChecked()
  await askSwitch.click()
  const question = admin.getByRole('dialog', { name: 'Desligar o sinal?' })
  await expect(question).toBeVisible()
  await shot(admin, size, 'configuracoes-desligar-sinal', { name: 'Desligar o sinal?', buttons: ['Desligar', 'Voltar'] })
  await question.getByRole('button', { name: 'Desligar' }).click()
  await expect(askSwitch).not.toBeChecked()
  await expect(admin.getByLabel('Sinal (%)')).toHaveCount(0)
  await admin.getByRole('button', { name: 'Salvar', exact: true }).first().click()
  await expect(admin.getByText('Configurações salvas.')).toBeVisible()

  // No sinal: the client pays the whole order, frete included, when it is made.
  const none = await orderLoose(shop, store.owner.slug, [store.secondItem], true, size, 'sem-sinal')
  await expect(shop.getByText('Total do pedido: R$ 120,00')).toBeVisible()
  await expect(shop.getByText('Chave PIX')).toHaveCount(0)
  await expect(shop.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
  await shot(shop, size, 'sem-sinal-pedido-feito')
  expect(await payCheckout(shop, request)).toBe('Pagamento recebido!')
  await expectPaidAndReleased(admin, store.api, none.number, 'O sistema registrou o saldo de R$ 120,00 (Pix, Asaas)')

  // Back on: the same cart asks for the sinal again.
  await admin.goto('/configuracoes')
  await admin.getByRole('switch', { name: 'Pedir sinal' }).click()
  await expect(admin.getByLabel('Sinal (%)')).toHaveValue('50')
  await admin.getByRole('button', { name: 'Salvar', exact: true }).first().click()
  await expect(admin.getByText('Configurações salvas.')).toBeVisible()

  // "Pede sinal" off on the filter: a cart of only the filter asks for the whole order; with the exhaust, it asks the sinal.
  await setAsksDeposit(store.api, store.secondItem, false)
  const filterOnly = await orderLoose(shop, store.owner.slug, [store.secondItem], true, size, 'item-sem-sinal')
  expect(await payCheckout(shop, request)).toBe('Pagamento recebido!')
  await expectPaidAndReleased(admin, store.api, filterOnly.number, 'O sistema registrou o saldo de R$ 120,00 (Pix, Asaas)')

  await orderLoose(shop, store.owner.slug, [store.item, store.secondItem], false, size, 'carrinho-misto')
  await expect(shop.getByText('Sinal: R$ 285,00')).toBeVisible()
  await expect(paymentBlock(shop, 'Forma de pagamento')).toBeVisible()
  await shot(shop, size, 'carrinho-misto-pedido-feito')
}

/**
 * changeDiscount opens "Alterar pedido" of order `id`, checks the warning of
 * an open Cobrança when `openCharge`, sets "Desconto" and saves. It resolves
 * once the API saved the change, so the caller knows the order changed.
 */
async function changeDiscount(admin: Page, id: string, discount: string, openCharge: boolean, size: Size, label: string): Promise<void> {
  await admin.goto(`/pedidos/${id}/alterar`)
  await expect(admin.getByLabel('Desconto')).toBeVisible()
  const warning = admin.getByText('Este pedido tem cobrança aberta. Ao salvar, ela é cancelada e o link para de funcionar.')
  if (openCharge) await expect(warning).toBeVisible()
  else await expect(warning).toHaveCount(0)
  await admin.getByLabel('Desconto').fill(discount)
  // The sinal is paid: changing a paid order needs the client's approval (order:manage).
  await admin.getByLabel('O cliente aprovou a mudança').check()
  await shot(admin, size, label)
  const saved = admin.waitForResponse((response) => response.request().method() === 'PUT' && new URL(response.url()).pathname === `/api/v1/admin/orders/${id}`)
  await admin.getByRole('button', { name: 'Salvar alterações' }).click()
  expect((await saved).status(), 'the change is saved').toBe(200)
  await expect(admin.getByText('Pedido alterado.')).toBeVisible()
}

/**
 * latePaymentFlow is scenario (g): the client pays the sinal at checkout; a
 * staff Cobrança of the saldo is cancelled by the system when the order's
 * values change; then the client opens a Pix for the new saldo, the order
 * shrinks below it, and the payment that arrives anyway becomes "A devolver"
 * on the order and in Hoje, which the Dono gives back.
 */
export async function latePaymentFlow(admin: Page, request: APIRequestContext, size: Size): Promise<void> {
  const store = await paymentStore(admin, request, size === 'phone' ? 'fonetarde' : 'tarde', 'store')
  const shop = await admin.context().newPage()
  await ownPaymentAddress(shop)
  const order = await placeStoreOrder(shop, store.owner.slug, client)
  const id = await orderId(store.api, order.number)
  expect(await payCheckout(shop, request)).toBe('Sinal recebido!')

  // A staff Cobrança of the saldo, then a change of the order's values: the system cancels it.
  await admin.goto(`/pedidos/${id}`)
  const charges = admin.getByRole('region', { name: 'Cobranças' })
  await reloadUntil(admin, () => expect(charges.getByRole('button', { name: 'Cobrar pelo Asaas' })).toBeVisible())
  await charges.getByRole('button', { name: 'Cobrar pelo Asaas' }).click()
  const dialog = admin.getByRole('dialog', { name: 'Cobrar pelo Asaas' })
  await dialog.getByLabel('Saldo: R$ 260,00').check()
  await dialog.getByRole('button', { name: 'Criar cobrança' }).click()
  await expect(dialog.getByText('Cobrança criada.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Fechar' }).click()
  await expect(charges.getByText('Aberta')).toBeVisible()
  await changeDiscount(admin, id, '20,00', true, size, 'alterar-com-cobranca')
  await admin.goto(`/pedidos/${id}`)
  await reloadUntil(admin, () => expect(charges.getByText('O sistema cancelou a cobrança de R$ 260,00 (o pedido mudou)')).toBeVisible())
  await expect(charges.getByText('Cancelada')).toBeVisible()
  await shot(admin, size, 'pedido-cobranca-cancelada')

  // The client opens a Pix for the new saldo (R$ 240,00); the order then shrinks to R$ 320,00, a saldo of R$ 60,00, and the Pix is paid anyway.
  await shop.goto(order.trackingLink)
  const block = paymentBlock(shop, 'Pedido confirmado!')
  await expect(block.getByText('R$ 240,00')).toBeVisible()
  await block.getByRole('button', { name: 'Pagar o pedido agora' }).click()
  const late = await openPix(shop, block)
  await changeDiscount(admin, id, '200,00', true, size, 'alterar-pedido-menor')
  await payOnFake(request, late)

  await admin.goto(`/pedidos/${id}`)
  await reloadUntil(admin, () => expect(charges.getByText('Pagamento online de R$ 240,00 acima do que falta. Devolva pelo Asaas.')).toBeVisible())
  await expect(charges.getByText('A devolver')).toBeVisible()
  await shot(admin, size, 'pedido-a-devolver')

  await admin.goto('/hoje')
  const need = admin.getByText('Pagamento online acima do que falta: devolva pelo Asaas.')
  await expect(need).toBeVisible()
  await expect(admin.getByText(order.number).first()).toBeVisible()
  await shot(admin, size, 'hoje-a-devolver')

  // The Dono gives it back from the order: the whole payment, and the entry leaves Hoje.
  await admin.goto(`/pedidos/${id}`)
  await charges.getByRole('button', { name: 'Devolver pelo Asaas o pagamento de R$ 240,00' }).click()
  const refund = admin.getByRole('dialog', { name: 'Devolver pelo Asaas' })
  await expect(refund).toBeVisible()
  await shot(admin, size, 'pedido-devolver-a-devolver', { name: 'Devolver pelo Asaas', buttons: ['Devolver', 'Voltar'] })
  await refund.getByRole('button', { name: 'Devolver' }).click()
  await expect(admin.getByText('Devolução pedida ao Asaas.')).toBeVisible()
  await reloadUntil(admin, () => expect(charges.getByText('Devolvida')).toBeVisible())
  await admin.goto('/hoje')
  await expect(admin.getByRole('heading', { name: 'Hoje' })).toBeVisible()
  await expect(need).toHaveCount(0)
}
