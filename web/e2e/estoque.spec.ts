import { expect, test } from '@playwright/test'

import { menuLink, seedSupplier } from './m6-support'
import { apiSession, createStore, expectNoWhatsappRequests, mailpitUrl, openedLink, signUp, stockRowAction, unique, watchWhatsapp } from './support'

// Estoque against the real stack (see admin.spec.ts for how to run it). An
// owner turns Estoque on in Configurações, makes an item of origin Estoque
// whose option "Tamanho" has "Separa o estoque" marked, and registers an
// entry, an adjustment and a Contagem for the variation "Tamanho: M". A
// minimum above what is available shows "Estoque baixo" in the list and on
// Hoje; "Repor estoque" puts a restock line in Compras (badge "Estoque"), which
// is sent to the supplier and received in Receber itens ("Para o estoque",
// "entrou no estoque"), and the level goes up (ADR 0032).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Estoque against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  const camiseta = 'Camiseta lisa'
  const variation = `${camiseta} · Tamanho: M`

  test('an owner stocks a variation, adjusts and counts it, and restocks it through Compras', async ({ page, request }) => {
    const owner = unique('estoque')
    const whatsapp = await watchWhatsapp(page)

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Estoque Teste', owner.slug)

    // Without Estoque there is no menu entry; Configurações turns it on and the menu shows it at once.
    await expect(menuLink(page, 'Estoque')).toHaveCount(0)
    await menuLink(page, 'Configurações').click()
    await expect(page.getByRole('heading', { name: 'Configurações', exact: true })).toBeVisible()
    await page.getByLabel('Usar Estoque').check()
    // Envio has its own Salvar on this screen, so this one is the form of "Prazos e sinal".
    await page.locator('form').filter({ hasText: 'Prazos e sinal' }).getByRole('button', { name: 'Salvar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Configurações salvas.' })).toBeVisible()
    await expect(menuLink(page, 'Estoque')).toBeVisible()

    const api = await apiSession(request, owner.email)
    await seedSupplier(api, 'Malharia Norte')

    // Catálogo: an item of origin Estoque, whose option "Tamanho" separates the stock.
    await menuLink(page, 'Catálogo').click()
    await page.getByRole('button', { name: 'Novo item' }).first().click()
    await page.getByLabel('Nome', { exact: true }).fill(camiseta)
    await page.getByLabel('Origem', { exact: true }).selectOption({ label: 'Estoque' })
    await page.getByLabel('Preço', { exact: true }).fill('80,00')
    await page.getByLabel('Fornecedor principal', { exact: true }).selectOption({ label: 'Malharia Norte' })
    await page.getByLabel('Prazo do fornecedor (dias)').fill('7')
    await page.getByLabel('Custo', { exact: true }).fill('35,00')
    await page.getByRole('button', { name: 'Nova opção' }).click()
    await page.getByLabel('Nome da opção').fill('Tamanho')
    await page.getByRole('group', { name: 'Escolha 1' }).getByLabel('Escolha', { exact: true }).fill('M')
    await page.getByRole('button', { name: 'Adicionar escolha' }).click()
    await page.getByRole('group', { name: 'Escolha 2' }).getByLabel('Escolha', { exact: true }).fill('G')
    await expect(page.getByText('Cada escolha tem sua própria contagem, como tamanho ou cor. Deixe desmarcado para opções como gravação.')).toBeVisible()
    await page.getByLabel('Separa o estoque').check()
    await page.getByRole('button', { name: 'Salvar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Item salvo.' })).toBeVisible()
    // The mark is kept: the saved item opens with it checked.
    await page.getByRole('row', { name: new RegExp(camiseta) }).getByRole('button', { name: camiseta }).click()
    await expect(page.getByLabel('Separa o estoque')).toBeChecked()
    await page.getByRole('button', { name: 'Cancelar' }).click()

    // Estoque: nothing yet, then an Entrada of the variation "Tamanho: M".
    await menuLink(page, 'Estoque').click()
    await expect(page.getByRole('heading', { name: 'Estoque', exact: true })).toBeVisible()
    await expect(page.getByText('Nenhum item em estoque ainda. Use Entrada para registrar o que você tem.')).toBeVisible()
    await page.getByRole('button', { name: 'Entrada', exact: true }).click()
    const entry = page.getByRole('dialog', { name: 'Entrada', exact: true })
    await entry.getByLabel('Item', { exact: true }).fill('Camiseta')
    await entry.getByRole('button', { name: camiseta }).click()
    // The option that separates the stock is a required choice.
    await entry.getByLabel('Quantidade').fill('10')
    await entry.getByRole('button', { name: 'Registrar entrada' }).click()
    await expect(entry.getByText('Escolha Tamanho.')).toBeVisible()
    await entry.getByLabel('Tamanho').selectOption({ label: 'M' })
    await entry.getByRole('button', { name: 'Registrar entrada' }).click()
    await expect(page.getByRole('status').filter({ hasText: `Entrada registrada: 10× ${camiseta} · Tamanho: M.` })).toBeVisible()

    const row = page.locator('tbody tr', { hasText: 'Tamanho: M' })
    await expect(row.locator('td[data-label="Em estoque"]')).toHaveText('10')
    await expect(row.locator('td[data-label="Reservado"]')).toHaveText('0')
    await expect(row.locator('td[data-label="Disponível"]')).toHaveText('10')
    await expect(row.getByText('Estoque baixo')).toHaveCount(0)

    // Ajustar: the same quantity is refused, then a loss takes it to 8.
    await stockRowAction(page, row, 'Ajustar')
    const adjust = page.getByRole('dialog', { name: 'Ajustar', exact: true })
    await adjust.getByLabel('Motivo').selectOption({ label: 'Perda' })
    await adjust.getByRole('button', { name: 'Salvar ajuste' }).click()
    await expect(adjust.getByText('A quantidade é a mesma de agora.')).toBeVisible()
    await adjust.getByLabel('Nova quantidade em estoque').fill('8')
    await adjust.getByRole('button', { name: 'Salvar ajuste' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Estoque ajustado:' })).toContainText('agora tem 8.')
    await expect(row.locator('td[data-label="Em estoque"]')).toHaveText('8')

    // Movimentos names each one, by its name.
    await stockRowAction(page, row, 'Movimentos')
    const movements = page.getByRole('dialog', { name: `Movimentos de ${variation}`, exact: true })
    await expect(movements.getByText('Entrada', { exact: true })).toBeVisible()
    await expect(movements.getByText('Ajuste: Perda')).toBeVisible()
    await movements.getByRole('button', { name: 'Fechar' }).click()
    await expect(movements).toBeHidden()

    // Contagem: only the difference becomes an adjustment (8 on the shelf, 7 counted).
    await page.getByRole('tab', { name: 'Contagem' }).click()
    await expect(page.getByText('Conte o que está na prateleira. Só as diferenças viram ajustes.')).toBeVisible()
    await expect(page.getByText('Nenhuma diferença para salvar.')).toBeVisible()
    const counted = page.locator('li.row', { hasText: 'Tamanho: M' })
    await counted.getByLabel('Contado').fill('7')
    await expect(counted.getByText('−1')).toBeVisible()
    await page.getByRole('button', { name: 'Salvar contagem (1 diferença)' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Contagem salva: 1 item ajustado.' })).toBeVisible()
    await expect(counted.getByText('Em estoque: 7')).toBeVisible()
    await page.getByRole('tab', { name: 'Itens' }).click()

    // Estoque mínimo: 10 is above the 7 available, so the row and Hoje say "Estoque baixo".
    await stockRowAction(page, row, 'Estoque mínimo')
    const minimum = page.getByRole('dialog', { name: 'Estoque mínimo', exact: true })
    await minimum.getByLabel('Avisar quando o disponível ficar abaixo de').fill('10')
    await minimum.getByRole('button', { name: 'Salvar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Mínimo salvo.' })).toBeVisible()
    await expect(row.getByText('Estoque baixo')).toBeVisible()
    await expect(row.locator('td[data-label="Mínimo"]')).toHaveText('10')
    await page.getByLabel('Estoque baixo', { exact: true }).check()
    await expect(page.locator('tbody tr')).toHaveCount(1)

    await menuLink(page, 'Hoje').click()
    await expect(page.getByRole('heading', { name: 'Hoje' })).toBeVisible()
    await expect(page.getByText(`Estoque baixo: ${variation} (7 de 10).`)).toBeVisible()

    // Repor estoque, from Hoje: it opens the sheet for that item with the quantity filled (10 less 7).
    await page.getByRole('link', { name: `Repor estoque: ${variation}` }).click()
    const restock = page.getByRole('dialog', { name: 'Repor estoque', exact: true })
    await expect(restock.getByLabel('Quantidade')).toHaveValue('3')
    await expect(restock.getByText('Entra em Compras para Malharia Norte.')).toBeVisible()
    await restock.getByRole('button', { name: 'Adicionar a Compras' }).click()
    await expect(page.getByRole('status').filter({ hasText: `3× ${variation} adicionado a Compras.` })).toBeVisible()
    await page.getByRole('link', { name: 'Ver em Compras' }).click()

    // Compras: the restock line has the badge "Estoque" and no order, and is sent like any other line.
    await expect(page.getByRole('heading', { name: 'Compras', exact: true })).toBeVisible()
    const card = page.getByRole('article', { name: 'Malharia Norte' })
    await expect(card.getByRole('checkbox', { name: `3× ${camiseta}` })).toBeChecked()
    await expect(card.getByText('Estoque', { exact: true })).toBeVisible()
    await expect(card.getByRole('link', { name: /^P-\d{4}$/ })).toHaveCount(0)
    await expect(card.getByText(/Precisa chegar até/)).toHaveCount(0)
    await expect(card.getByRole('button', { name: `Remover 3× ${camiseta}` })).toBeVisible()
    await card.getByRole('button', { name: 'Enviar pelo WhatsApp' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Pedido de compra C-0001 criado.' })).toBeVisible()
    await expect.poll(async () => (await whatsapp.opened()).length).toBe(1)
    const text = new URL(await openedLink(whatsapp, 0)).searchParams.get('text') ?? ''
    expect(text).toContain('C-0001')
    expect(text).toContain(`3× ${camiseta}`)

    // Receber itens: a line for the stock, "Tudo certo", and the notice says it entered the stock.
    await page.getByRole('link', { name: 'Ver pedido de compra' }).click()
    await expect(page.getByRole('heading', { name: 'Pedido de compra C-0001' })).toBeVisible()
    await page.getByRole('link', { name: 'Receber itens' }).click()
    await expect(page.getByRole('heading', { name: 'C-0001 · Malharia Norte' })).toBeVisible()
    await expect(page.getByText('Para o estoque', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: `Tudo certo: ${camiseta}` }).click()
    await page.getByRole('button', { name: 'Salvar recebimento' }).click()
    await expect(page.getByText('Recebimento salvo.')).toBeVisible()
    await expect(page.getByText(`3× ${camiseta} entrou no estoque.`)).toBeVisible()

    // The level went up: 7 + 3 = 10, which is no longer below the minimum.
    await menuLink(page, 'Estoque').click()
    // The filter "Estoque baixo" stays on between visits, and nothing is below its minimum any more.
    await expect(page.getByText('Nenhum item encontrado.')).toBeVisible()
    await page.getByLabel('Todos', { exact: true }).check()
    await expect(row.locator('td[data-label="Em estoque"]')).toHaveText('10')
    await expect(row.locator('td[data-label="Disponível"]')).toHaveText('10')
    await expect(row.getByText('Estoque baixo')).toHaveCount(0)
    await stockRowAction(page, row, 'Movimentos')
    await expect(page.getByRole('dialog', { name: `Movimentos de ${variation}`, exact: true }).getByText('Recebido (C-0001)')).toBeVisible()
    await page.getByRole('button', { name: 'Fechar' }).click()

    // Nothing was sent automatically: one link opened, the API's, and the browser asked WhatsApp for nothing.
    expect(await whatsapp.opened()).toHaveLength(1)
    expectNoWhatsappRequests(whatsapp)
  })
})
