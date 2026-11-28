import { expect, test } from '@playwright/test'

import { brDate, enterStock, menuLink, placeOrderOf, seedInHouseItem, seedStockItem, seedSupplier, seedToOrderItem, updateSettings } from './m6-support'
import { apiSession, createStore, expectNoWhatsappRequests, mailpitUrl, signUp, unique, watchWhatsapp } from './support'

// The "Done when" of milestone 6, against the real stack (see admin.spec.ts
// for how to run it): one order mixes a `to_order` item, a `stock` item and an
// `in_house` item. Its delivery date comes from the slowest item, which the
// API shows; then the deposit reserves the stock item ("Reservado do estoque"),
// the bought item is bought and received, the in-house item is produced, the
// order moves into Montagem, every item is installed and the order is
// delivered. Dates are the API's: the test only compares them.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('A mixed order against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(240_000)

  const bought = 'Banco de couro'
  const shelf = 'Capa de moto'
  const made = 'Suporte feito na casa'

  test('the delivery date follows the slowest item, and the order goes from deposit to delivered', async ({ page, request }) => {
    const owner = unique('misto')
    const whatsapp = await watchWhatsapp(page)

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Misto Teste', owner.slug)
    const api = await apiSession(request, owner.email)
    await updateSettings(api, { stockEnabled: true, productionEnabled: true })
    // The menu reads the store's features when the session starts.
    await page.reload()

    // The bought item takes 15 days, the item made in-house 10 and the one on the shelf none beyond assembly.
    const supplier = await seedSupplier(api, 'Couros Silva')
    const boughtItem = await seedToOrderItem(api, supplier, { name: bought, priceCents: 90000 }, 15)
    const shelfItem = await seedStockItem(api, supplier, { name: shelf, priceCents: 20000 })
    const madeItem = await seedInHouseItem(api, { name: made, priceCents: 30000 }, 10)
    await enterStock(api, shelfItem, [], 4, `${owner.slug}-entry`)

    // The API's quote for each item alone, then for the three together: the mixed order is dated like the slowest.
    const quote = async (...ids: string[]): Promise<string> => {
      const answer = await api.send<{ deliveryDate: string }>('POST', '/api/v1/admin/orders/quote', { lines: ids.map((itemId) => ({ itemId, quantity: 1 })), terms: { handover: 'pickup' } })
      return answer.deliveryDate
    }
    const [boughtAlone, shelfAlone, madeAlone, mixed] = [await quote(boughtItem.id), await quote(shelfItem.id), await quote(madeItem.id), await quote(boughtItem.id, shelfItem.id, madeItem.id)]
    expect(mixed, 'the mixed order is dated like the bought item, the slowest').toBe(boughtAlone)
    expect(shelfAlone < madeAlone && madeAlone < boughtAlone, `dates: shelf ${shelfAlone}, made ${madeAlone}, bought ${boughtAlone}`).toBe(true)

    const order = await placeOrderOf(
      api,
      [
        { itemId: boughtItem.id, quantity: 1 },
        { itemId: shelfItem.id, quantity: 1 },
        { itemId: madeItem.id, quantity: 1 },
      ],
      owner.slug,
      false,
    )
    expect(order.number).toBe('P-0001')
    expect(order.deliveryDate).toBe(mixed)

    // The order screen shows the API's date, and the three origins.
    await menuLink(page, 'Pedidos').click()
    await page.getByRole('link', { name: order.number }).click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
    const delivery = page.getByRole('region', { name: 'Entrega' })
    await expect(delivery.getByText(/^Entrega prevista:/)).toContainText(brDate(mixed))
    await expect(page.getByRole('row', { name: new RegExp(bought) })).toContainText('Sob encomenda')
    await expect(page.getByRole('row', { name: new RegExp(shelf) })).toContainText('Estoque')
    await expect(page.getByRole('row', { name: new RegExp(made) })).toContainText('Produção própria')

    // The deposit releases the order: the stock item is reserved, the others wait for Compras and Produção.
    await page.getByRole('button', { name: 'Registrar pagamento' }).click()
    const payment = page.getByRole('dialog')
    await payment.getByLabel('Forma').selectOption({ label: 'Pix' })
    await payment.getByRole('button', { name: 'Registrar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Pagamento registrado.' })).toBeVisible()
    await expect(page.getByRole('row', { name: new RegExp(shelf) }).getByText('Reservado do estoque', { exact: true })).toBeVisible()
    await expect(delivery.getByText(/^Entrega prevista:/)).toContainText(brDate(mixed))

    // Estoque: one of the four units is held for the order.
    await menuLink(page, 'Estoque').click()
    const stockRow = page.locator('tbody tr', { hasText: shelf })
    await expect(stockRow.locator('td[data-label="Em estoque"]')).toHaveText('4')
    await expect(stockRow.locator('td[data-label="Reservado"]')).toHaveText('1')
    await expect(stockRow.locator('td[data-label="Disponível"]')).toHaveText('3')

    // Compras: only the bought item is to buy; it is sent and received.
    await menuLink(page, 'Compras').click()
    const card = page.getByRole('article', { name: 'Couros Silva' })
    await expect(card.getByRole('checkbox', { name: `1× ${bought}` })).toBeChecked()
    await expect(card.getByRole('checkbox', { name: `1× ${shelf}` })).toHaveCount(0)
    await expect(card.getByRole('checkbox', { name: `1× ${made}` })).toHaveCount(0)
    await card.getByRole('button', { name: 'Enviar pelo WhatsApp' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Pedido de compra C-0001 criado.' })).toBeVisible()
    await page.getByRole('tab', { name: 'Receber itens' }).click()
    await expect(page.getByRole('heading', { name: 'C-0001 · Couros Silva' })).toBeVisible()
    await page.getByRole('button', { name: `Tudo certo: ${bought}` }).click()
    await page.getByRole('button', { name: 'Salvar recebimento' }).click()
    await expect(page.getByText('Recebimento salvo.')).toBeVisible()

    // Produção: the item made in-house is in Na fila, started and finished.
    await menuLink(page, 'Produção').click()
    const job = page.getByRole('article', { name: `1× ${made}` })
    await job.getByRole('button', { name: /^Iniciar/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `${made} em Em produção.` })).toBeVisible()
    await page.getByRole('article', { name: `1× ${made}` }).getByRole('button', { name: /^Tudo certo/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `${made} pronto.` })).toBeVisible()

    // Pedido: every item is ready, so the order moves into Montagem, and each item is installed.
    await menuLink(page, 'Pedidos').click()
    await page.getByRole('link', { name: order.number }).click()
    await expect(page.getByRole('row', { name: new RegExp(bought) }).getByText('Recebida', { exact: true })).toBeVisible()
    await expect(page.getByRole('row', { name: new RegExp(made) }).getByText('Pronto', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Mover para Em montagem' }).click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0001' }).locator('xpath=..').getByText('Em montagem', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: `Marcar como instalada: ${bought}` }).click()
    await expect(page.getByRole('row', { name: new RegExp(bought) }).getByText('Instalada', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: `Marcar como instalada: ${shelf}` }).click()
    await expect(page.getByRole('row', { name: new RegExp(shelf) }).getByText('Instalada', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: `Marcar como instalado: ${made}` }).click()
    await expect(page.getByRole('row', { name: new RegExp(made) }).getByText('Instalado', { exact: true })).toBeVisible()

    // Delivered: Pronto, the balance, then the handover.
    const title = page.getByRole('heading', { name: 'Pedido P-0001' }).locator('xpath=..')
    await page.getByRole('button', { name: 'Mover para Pronto' }).click()
    await expect(title.getByText('Pronto', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Registrar pagamento' }).click()
    await expect(page.getByRole('dialog').getByLabel('Tipo')).toHaveValue('balance')
    await page.getByRole('dialog').getByRole('button', { name: 'Registrar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Pagamento registrado.' })).toBeVisible()
    await page.getByRole('button', { name: 'Mover para Entregue' }).click()
    await page.getByRole('dialog').getByLabel('Retirada na loja').check()
    await page.getByRole('dialog').getByRole('button', { name: 'Mover para Entregue' }).click()
    await expect(title.getByText('Entregue', { exact: true })).toBeVisible()
    await expect(delivery.getByText(/^Entrega prevista:/)).toContainText(brDate(mixed))

    // The installed stock item takes its unit off the shelf: 3 left, none held.
    await menuLink(page, 'Estoque').click()
    await expect(stockRow.locator('td[data-label="Em estoque"]')).toHaveText('3')
    await expect(stockRow.locator('td[data-label="Reservado"]')).toHaveText('0')

    expectNoWhatsappRequests(whatsapp)
  })
})
