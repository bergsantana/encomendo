import { expect, test } from '@playwright/test'

import { runStoreFlow } from './m7-store-flow'
import { ownClientAddresses, publishStorePage, storeOrigin } from './m7-support'
import { seedSwapKit } from './m7-swap'
import { takeOrders } from './m10-payments-support'
import { apiSession, createStore, fillDocument, mailpitUrl, signUp, unique, validCpf } from './support'

// The milestone 7 "Done when" flow against the real stack at desktop width
// (see admin.spec.ts for how to run it, and m7-store-flow.ts for the flow): a
// client orders from `{slug}.localhost` with no account, pays the sinal through
// the fake Asaas (ADR 0048), and the client signs in with an emailed code and finds the order in
// Minhas encomendas on the store host and on `conta`. The phone twin is
// phone-store.spec.ts. Chromium resolves *.localhost itself; Node does not,
// so the API calls of the setup go to the stack's address (apiSession).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the store page against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('a client orders without an account, pays the sinal through Asaas, and the client finds the order in Minhas encomendas', async ({ page, request }) => {
    await runStoreFlow(page, request, { phone: false })
  })

  test('a kit swap and a client option are priced by the server, and the placed order holds the same total', async ({ page, request }) => {
    const owner = unique('troca')
    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Oficina Troca', owner.slug)
    const api = await apiSession(request, owner.email)
    const swap = await seedSwapKit(api)
    await publishStorePage(api, 'Bancos e manoplas')
    await takeOrders(api, request, owner)

    const shop = await page.context().newPage()
    await ownClientAddresses(shop)
    await shop.goto(`${storeOrigin(owner.slug)}/?secao=kits`)
    await shop.getByRole('button', { name: `Ver kit ${swap.kit}` }).click()
    await expect(shop.getByRole('heading', { name: swap.kit })).toBeVisible()
    // The kit costs less than its items: 700 + 150 for R$ 800.
    await expect(shop.getByText(/Separados: R\$\s850,00/)).toBeVisible()

    // The required option comes first, and its dearer choice shows its price and days.
    await shop.getByRole('button', { name: 'Adicionar ao pedido' }).click()
    await expect(shop.getByText(`Escolha ${swap.option}.`)).toBeVisible()
    await shop.getByLabel(new RegExp(swap.choice)).check()
    await expect(shop.getByText('+ R$ 30,00').first()).toBeVisible()
    await expect(shop.getByText('+ 2 dias').first()).toBeVisible()

    // The swap says what the kit costs after it (910 against 800: the discount is lost), without the option, which the quote adds.
    await shop.getByRole('button', { name: `Trocar ${swap.swappable}` }).click()
    const sheet = shop.getByRole('dialog', { name: /^Trocar / })
    await expect(sheet).toContainText('+ R$ 110,00')
    await expect(sheet).toContainText(/Com esta troca o kit perde o desconto e passa a custar R\$\s910,00\./)
    await sheet.getByRole('button', { name: `Usar esta (${swap.instead})` }).click()
    await expect(shop.getByText(`1× ${swap.instead}`)).toBeVisible()
    await shop.getByRole('button', { name: 'Adicionar ao pedido' }).click()
    await expect(shop.getByText('Kit adicionado ao pedido.')).toBeVisible()
    await shop.getByRole('button', { name: 'Ver pedido' }).first().click()

    // 760 + 150 + 30 for the option: a swapped kit is the sum of its items.
    await expect(shop.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
    await expect(shop.getByText(/R\$\s940,00/).first()).toBeVisible()
    await shop.getByRole('button', { name: 'Continuar' }).click()
    await shop.getByLabel('Nome', { exact: true }).fill('Rafael Lima')
    await shop.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(shop, validCpf)
    await shop.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
    await expect(shop.getByRole('heading', { name: 'Pedido P-0001: falta pagar' })).toBeVisible()

    // What the order holds is what the quote said.
    const link = (await shop.getByText(/\/p\/\S+$/).textContent())?.trim() ?? ''
    await shop.goto(link)
    await expect(shop.getByText(/Total\s*R\$\s940,00/)).toBeVisible()
    await expect(shop.getByText(`1× ${swap.instead}`)).toBeVisible()
    await expect(shop.getByText(swap.choice)).toBeVisible()
  })
})
