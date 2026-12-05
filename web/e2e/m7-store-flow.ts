import { expect, type APIRequestContext, type Page } from '@playwright/test'

import { payCheckout, takeOrders } from './m10-payments-support'
import { contaOrigin, ownClientAddresses, publishStorePage, seedPortalCatalog, storeOrigin } from './m7-support'
import { updateSettings } from './m6-support'
import { statusAfterDeposit } from './m8-support'
import {
  apiSession,
  createStore,
  expectNoSideScroll,
  expectNoWhatsappRequests,
  expectThumbSized,
  fillDocument,
  mailpitUrl,
  signUp,
  unique,
  validCpf,
  watchWhatsapp,
} from './support'

// The milestone 7 "Done when" flow, shared by store-real.spec.ts (desktop) and
// phone-store.spec.ts (390 x 844): a client orders from a store page without
// an account, pays the sinal through Asaas (the fake, ADR 0048) and the owner
// finds it in the admin, and the client signs in with an emailed code, adds the order to the account and finds it in
// Minhas encomendas on the store host and on conta. Everything a client's
// browser receives is checked for what it must never hold (ADR 0033).

interface Attribute {
  id: string
  name: string
  values: { id: string; label: string }[]
}

/** internalData is what no response to a client may hold: a supplier, a cost, a margin or an alert (docs/product, "Clients never see internal data"). */
const internalData = /Escapes do Sul|supplier|fornecedor|cost|custo|margin|margem|pode atrasar|at_risk|sourcing/i

/** Watched is what the store page's browser saw on the wire. */
interface Watched {
  /** bodies are the JSON answers of /api/v1/store/* and /api/v1/me/*, with their paths. */
  bodies: { path: string; body: string }[]
  /** violations are the console errors that name the Content-Security-Policy. */
  violations: string[]
  pending: Promise<void>[]
}

function watchWire(page: Page, watched: Watched): void {
  page.on('response', (response) => {
    const path = new URL(response.url()).pathname
    if (!/^\/api\/v1\/(store|me)(\/|$)/.test(path)) return
    watched.pending.push(
      response.text().then(
        (body) => {
          watched.bodies.push({ path, body })
        },
        // A body lost to a navigation is not a body the client saw.
        () => undefined,
      ),
    )
  })
  page.on('console', (message) => {
    if (message.type() === 'error' && /Content Security Policy|Refused to/i.test(message.text())) watched.violations.push(message.text())
  })
}

/**
 * emailedCode waits until Mailpit holds `count` access-code emails for
 * `email` and returns the code of the newest. Other mail to the same address
 * (the order's confirmation, which the worker's relay sends on its own clock)
 * has no code and is never counted, so it can arrive before or after.
 */
export async function emailedCode(request: APIRequestContext, email: string, count: number): Promise<string> {
  let newest = ''
  await expect
    .poll(
      async () => {
        const found = await request.get(`${mailpitUrl}/api/v1/search`, { params: { query: `to:${email}` } })
        expect(found.ok(), `Mailpit at ${mailpitUrl} answered ${found.status()}`).toBe(true)
        const messages = ((await found.json()) as { messages?: { ID: string }[] }).messages ?? []
        const codes: string[] = []
        // Mailpit lists newest first.
        for (const { ID } of messages) {
          const message = await request.get(`${mailpitUrl}/api/v1/message/${ID}`)
          expect(message.ok(), `Mailpit at ${mailpitUrl} answered ${message.status()}`).toBe(true)
          // The code email says "Use o código 123456 para entrar." (adapter/notify loginCodeText); nothing else in a mail is a code.
          const match = /Use o código (\d{6}) para entrar/.exec(((await message.json()) as { Text: string }).Text)
          if (match?.[1] !== undefined) codes.push(match[1])
        }
        newest = codes[0] ?? ''
        return codes.length
      },
      { message: `${count} access-code email(s) to ${email} in Mailpit`, timeout: 30_000 },
    )
    .toBeGreaterThanOrEqual(count)
  return newest
}

/** signInWithCode asks for the code of `email` on an open Entrar page and types it; `count` is how many access-code emails the address holds then. */
export async function signInWithCode(page: Page, request: APIRequestContext, email: string, count: number): Promise<void> {
  await page.getByLabel('E-mail').fill(email)
  await page.getByRole('button', { name: 'Receber código' }).click()
  await expect(page.getByText(`Enviamos um código de 6 dígitos para ${email}.`)).toBeVisible()
  await page.getByLabel('Código').fill(await emailedCode(request, email, count))
  await page.getByRole('button', { name: 'Entrar' }).click()
}

/** StoreFlow says how the flow checks the size: at phone width it also looks for sideways scroll and 48 px targets. */
export interface StoreFlow {
  phone: boolean
}

/**
 * runStoreFlow runs the whole flow on `admin`, an admin page of the stack at
 * the size under test, and a store page opened in the same browser context.
 */
export async function runStoreFlow(admin: Page, request: APIRequestContext, { phone }: StoreFlow): Promise<void> {
  const owner = unique(phone ? 'fonestore' : 'store')
  const client = unique('cliente')
  const storeName = 'Oficina Loja'
  const description = 'Escapamentos e filtros para a sua moto'

  // The store: a template, a catalog on the page, the page set and published.
  await signUp(admin, 'Elisa Prado', owner.email)
  await createStore(admin, storeName, owner.slug)
  const api = await apiSession(request, owner.email)
  await updateSettings(api, { whatsappPhone: '5592991234567' })
  const current = await api.send<{ version: number }>('GET', '/api/v1/admin/portal')
  await api.send('PUT', '/api/v1/admin/portal/template', { key: 'motos', version: current.version })
  const attributes = await api.send<{ items: Attribute[] }>('GET', '/api/v1/admin/catalog/attributes')
  const moto = attributes.items.find((attribute) => attribute.name === 'Moto')
  expect(moto, 'the Motos template adds the field Moto').toBeDefined()
  const cg = moto?.values.find((value) => value.label === 'CG 160')?.id ?? ''
  const catalog = await seedPortalCatalog(api, true, [cg])
  // Before Publicar the store host says so; an address nobody owns says it is not found.
  const early = await admin.context().newPage()
  await early.goto(storeOrigin(owner.slug))
  await expect(early.getByText('Loja em preparação. Volte em breve.')).toBeVisible()
  await expect(early.getByText(catalog.kit)).toHaveCount(0)
  await early.goto(storeOrigin(`sem-loja-${owner.slug}`))
  await expect(early.getByText('Loja não encontrada.')).toBeVisible()
  await expect(early.getByRole('link', { name: 'Ir para Minhas encomendas' })).toBeVisible()
  await early.close()
  await publishStorePage(api, description)
  await takeOrders(api, request, owner)

  // The client's browser: no account, WhatsApp watched, the wire recorded.
  // Both client pages exist before the watch, so the only page it may see open is one that escaped.
  const shop = await admin.context().newPage()
  const conta = await admin.context().newPage()
  await ownClientAddresses(shop)
  await ownClientAddresses(conta)
  const whatsapp = await watchWhatsapp(shop)
  conta.on('request', (request) => whatsapp.requests.push(request.url()))
  const watched: Watched = { bodies: [], violations: [], pending: [] }
  watchWire(shop, watched)
  const sized = async (): Promise<void> => {
    if (phone) await expectNoSideScroll(shop)
  }

  const home = await shop.goto(storeOrigin(owner.slug))
  expect(home?.headers()['content-security-policy'], 'a store host holds no third-party script').toContain("script-src 'self';")
  expect(home?.headers()['referrer-policy']).toBe('same-origin')
  // The head comes from the API through nginx's SSI, before the app boots.
  await expect(shop).toHaveTitle(storeName)
  await expect(shop.locator('meta[name="description"]')).toHaveAttribute('content', description)
  await expect(shop.getByRole('heading', { name: storeName })).toBeVisible()
  await expect(shop.getByText(description)).toBeVisible()

  // Falar com a loja is the API's wa.me link; the menu closes with its own button, as a phone has no Escape.
  await expect(shop.getByRole('link', { name: 'Falar com a loja' })).toHaveAttribute('href', /^https:\/\/wa\.me\/5592991234567\?text=/)
  await shop.getByRole('button', { name: 'Menu', exact: true }).click()
  const menu = shop.getByRole('navigation', { name: 'Menu da loja' })
  await expect(menu.getByRole('link', { name: 'Acompanhar pedido' })).toBeVisible()
  await expect(menu.getByRole('link', { name: 'Minhas encomendas' })).toBeVisible()
  if (phone) await expectThumbSized(48, menu.getByRole('link', { name: 'Minhas encomendas' }), menu.getByRole('button', { name: 'Fechar menu' }), shop.getByRole('link', { name: 'Falar com a loja' }))
  await menu.getByRole('button', { name: 'Fechar menu' }).click()
  await expect(menu).toBeHidden()

  // Serve em: nothing serves XRE 300 yet; CG 160 shows the kit.
  await expect(shop.getByRole('heading', { name: 'Qual a sua moto?' })).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'CG 160' }), shop.getByRole('button', { name: 'Ver tudo' }))
  await shop.getByRole('button', { name: 'XRE 300' }).click()
  await expect(shop.getByText('Nada para XRE 300 ainda. Veja tudo ou fale com a loja.')).toBeVisible()
  await shop.getByRole('button', { name: 'Remover filtro XRE 300' }).click()
  await shop.getByRole('button', { name: 'CG 160' }).click()
  await expect(shop.getByText('Mostramos só o que serve para CG 160.')).toBeVisible()

  // Kits prontos: the kit, its saving, then the order bar.
  await expect(shop.getByRole('link', { name: /Monte o seu/ })).toBeVisible()
  await shop.getByRole('link', { name: /Kits prontos/ }).click()
  await expect(shop.getByText(catalog.kit, { exact: true })).toBeVisible()
  await expect(shop.getByText('Economize R$ 50,00')).toBeVisible()
  await sized()
  await shop.getByRole('button', { name: `Ver kit ${catalog.kit}` }).click()
  await expect(shop.getByRole('heading', { name: catalog.kit })).toBeVisible()
  await expect(shop.getByText(`1× ${catalog.item}`)).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'Adicionar ao pedido' }))
  await shop.getByRole('button', { name: 'Adicionar ao pedido' }).click()
  await expect(shop.getByText('Kit adicionado ao pedido.')).toBeVisible()

  // Monte o seu: one more loose item.
  await shop.goto(storeOrigin(owner.slug))
  await shop.getByRole('link', { name: /Monte o seu/ }).click()
  await expect(shop.getByRole('heading', { name: 'Monte o seu' })).toBeVisible()
  await sized()
  const add = shop.getByRole('button', { name: `Adicionar ${catalog.secondItem}` })
  if (phone) await expectThumbSized(48, add, shop.getByLabel('Buscar peça'))
  await add.click()
  const bar = shop.getByRole('complementary', { name: 'Resumo do pedido' })
  await expect(bar).toContainText('2 peças')
  if (phone) await expectThumbSized(48, bar.getByRole('button', { name: 'Ver pedido' }))
  await bar.getByRole('button', { name: 'Ver pedido' }).click()

  // The quote is the server's: the total, the sinal and Pronto até.
  await expect(shop.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
  await expect(shop.getByText(/Total/).first()).toBeVisible()
  await expect(shop.getByText(/R\$\s640,00/).first()).toBeVisible()
  await expect(shop.getByText('Pagar agora')).toBeVisible()
  await expect(shop.getByText('Sinal (50%)')).toBeVisible()
  await expect(shop.getByText(/Pronto até \S+, \d{2}\/\d{2}\/\d{4}/)).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'Continuar' }))
  await shop.getByRole('button', { name: 'Continuar' }).click()

  // Finalizar without an account.
  await expect(shop.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
  await shop.getByLabel('Nome', { exact: true }).fill('Rafael Lima')
  await shop.getByLabel('WhatsApp').fill('(92) 99123-4567')
  await fillDocument(shop, validCpf)
  await shop.getByLabel('E-mail').fill(client.email)
  await sized()
  if (phone) await expectThumbSized(48, shop.getByLabel('Nome', { exact: true }), shop.getByLabel('WhatsApp'), shop.getByLabel('E-mail'), shop.getByRole('button', { name: 'Fazer pedido e pagar' }))
  await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

  // Every store page order is paid when it is made: the page asks for the sinal at once, through Asaas, and shows no PIX key (ADR 0048).
  await expect(shop.getByRole('heading', { name: 'Pedido P-0001: falta pagar' })).toBeVisible()
  await expect(shop.getByText(/Sinal: R\$\s320,00/)).toBeVisible()
  await expect(shop.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
  await expect(shop.getByRole('button', { name: 'Pagar com cartão' })).toBeVisible()
  await expect(shop.getByText('Chave PIX')).toHaveCount(0)
  await expect(shop.getByText('Enviar o comprovante')).toHaveCount(0)
  await expect(shop.getByText('Pagar depois')).toHaveCount(0)
  await expect(shop.getByText(`Enviamos a confirmação para ${client.email}.`)).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'Copiar link' }), shop.getByRole('button', { name: 'Pagar com Pix' }), shop.getByRole('link', { name: 'Entrar' }))
  const link = (await shop.getByText(new RegExp(`^${storeOrigin(owner.slug).replace(/[.]/g, '\\.')}/p/\\S+$`)).textContent())?.trim() ?? ''
  expect(link).toContain('/p/')

  // Acompanhar pedido: waiting for its payment, no date yet, and no referrer.
  const tracking = await shop.goto(link)
  expect(tracking?.headers()['referrer-policy']).toBe('no-referrer')
  await expect(shop.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
  await expect(shop.getByText('Aguardando pagamento', { exact: true }).first()).toBeVisible()
  await expect(shop.getByText(/Entrega prevista:/)).toHaveCount(0)
  await sized()

  // A link the server does not know says so, and a client with no account is sent to Entrar.
  await shop.goto(`${storeOrigin(owner.slug)}/p/tok_desconhecido`)
  await expect(shop.getByText(/Este link não vale mais|Não achamos este pedido/)).toBeVisible()
  await sized()
  await shop.goto(link)
  await expect(shop.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()

  // The client pays the sinal on the tracking link, by Pix, through the fake Asaas: the worker records it as the system.
  expect(await payCheckout(shop, request)).toBe('Sinal recebido!')
  await sized()

  // The owner sees the order in Pedidos with "Da loja"; the sinal is on it, paid through Asaas.
  await admin.goto('/pedidos')
  await expect(admin.getByRole('heading', { name: 'Pedidos', exact: true })).toBeVisible()
  await expect(admin.getByText('Da loja', { exact: true }).first()).toBeVisible()
  await admin.getByRole('link', { name: 'P-0001' }).first().click()
  await expect(admin.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
  await expect(admin.getByRole('region', { name: 'Pagamentos' }).getByText('Pix (Asaas)')).toBeVisible({ timeout: 60_000 })

  // The sinal moves the order on its own (ADR 0034): to the first status after the last one that waits for it, read from the store's list.
  const moved = await statusAfterDeposit(api)
  await expect(admin.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
  await expect(admin.getByRole('main').getByText(moved.label, { exact: true }).first()).toBeVisible()
  // "Histórico" starts closed on the order screen.
  await admin.getByRole('button', { name: 'Histórico', exact: true }).click()
  await expect(admin.getByText(`O sistema moveu para ${moved.label}`)).toBeVisible()
  // The client's tracking page shows the same step, by its client label, instead of "Aguardando pagamento".
  await shop.reload()
  await expect(shop.getByRole('listitem').filter({ hasText: 'Agora' })).toContainText(moved.clientLabel)
  await expect(shop.getByText('Aguardando pagamento', { exact: true })).toHaveCount(0)
  await sized()

  // The team moves the order from there: the items get their word then.
  const moves = admin.getByRole('button', { name: /^Mover para / })
  // The normal next step is a button of its own; with none ahead, every move sits behind "Outros status".
  if (!(await moves.first().isVisible())) await admin.getByRole('button', { name: 'Outros status', exact: true }).click()
  await moves.first().click()
  await expect(admin.getByText('Fornecedor e custo são fixados no sinal.')).toHaveCount(0)

  // The client's link now shows the promise.
  await shop.reload()
  await expect(shop.getByText(/Entrega prevista: \S+, \d{2}\/\d{2}\/\d{4}/)).toBeVisible()
  await expect(shop.getByText('Aguardando o sinal. A data é confirmada quando a loja recebe o sinal.')).toHaveCount(0)
  await expect(shop.getByText(/Pago\s*R\$\s320,00/)).toBeVisible()
  await expect(shop.getByText('A caminho').first()).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByRole('button', { name: 'Adicionar às minhas encomendas' }), shop.getByRole('link', { name: 'Falar com a loja' }).last())

  // Adicionar às minhas encomendas opens Entrar, signs in with the emailed code and adds the order at once.
  await shop.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
  await expect(shop.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  await sized()
  if (phone) await expectThumbSized(48, shop.getByLabel('E-mail'), shop.getByRole('button', { name: 'Receber código' }))
  await signInWithCode(shop, request, client.email, 1)
  await expect(shop).toHaveURL(/\/p\/[^/]+$/)
  await expect(shop.getByText('Pedido adicionado às suas encomendas.')).toBeVisible()

  // Minhas encomendas on the store host, kept across a reload by the client cookie.
  await shop.goto(`${storeOrigin(owner.slug)}/minhas-encomendas`)
  await expect(shop.getByRole('heading', { name: 'Minhas encomendas' })).toBeVisible()
  await expect(shop.getByText(`Conta: ${client.email}`)).toBeVisible()
  const card = shop.getByRole('link').filter({ hasText: 'P-0001' })
  await expect(card).toHaveCount(1)
  await expect(card).toContainText(storeName)
  await sized()
  if (phone) await expectThumbSized(48, card, shop.getByRole('button', { name: 'Sair' }))

  // The same on conta, where the cookie is another host's: one more code.
  watchWire(conta, watched)
  await conta.goto(`${contaOrigin()}/minhas-encomendas`)
  await expect(conta).toHaveURL(/\/entrar\?volta=/)
  const entrar = await conta.goto(`${contaOrigin()}/entrar`)
  expect(entrar?.headers()['content-security-policy'], 'conta alone runs the Google script').toContain('https://accounts.google.com/gsi/client')
  expect(entrar?.headers()['referrer-policy']).toBe('strict-origin')
  await expect(conta.getByRole('heading', { name: 'Entrar' })).toBeVisible()
  await signInWithCode(conta, request, client.email, 2)
  await expect(conta).toHaveURL(`${contaOrigin()}/minhas-encomendas`)
  await expect(conta.getByRole('link').filter({ hasText: 'P-0001' })).toHaveCount(1)
  if (phone) await expectNoSideScroll(conta)

  // Nothing a client's browser got or did is internal.
  await Promise.all(watched.pending)
  expect(watched.bodies.length, 'store and me answers were recorded').toBeGreaterThan(5)
  for (const { path, body } of watched.bodies) expect(body, `${path} holds internal data`).not.toMatch(internalData)
  expect(watched.violations, 'Content-Security-Policy violations').toEqual([])
  expectNoWhatsappRequests(whatsapp)
}
