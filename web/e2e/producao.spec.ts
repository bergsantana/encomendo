import { expect, test } from '@playwright/test'

import { menuLink, placeOrderOf, seedInHouseItem } from './m6-support'
import { apiSession, createStore, mailpitUrl, moveOrderTo, signUp, unique } from './support'

// Produção against the real stack (see admin.spec.ts for how to run it). An
// owner turns Produção própria on in Configurações, names two stages and sets
// a Capacidade por semana. An order with an item made in-house enters Na fila
// when its deposit is paid, is started, assigned and moved stage by stage to
// Pronto; Semanas counts its units against the capacity; the order screen
// shows the stage and, once the item is ready, lets the order move into
// Montagem (ADR 0032).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Produção against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  const mesa = 'Mesa de jantar'

  test('an owner runs an in-house item from Na fila to Pronto and into Montagem', async ({ page, request }) => {
    const owner = unique('producao')

    await signUp(page, 'Elisa Prado', owner.email)
    await createStore(page, 'Produção Teste', owner.slug)

    // Without Produção there is no menu entry. Configurações turns it on, with the capacity and two stages.
    await expect(menuLink(page, 'Produção')).toHaveCount(0)
    await menuLink(page, 'Configurações').click()
    await expect(page.getByRole('heading', { name: 'Configurações', exact: true })).toBeVisible()
    await expect(page.getByLabel('Capacidade por semana')).toHaveCount(0)
    await page.getByLabel('Usar Produção própria').check()
    await page.getByLabel('Capacidade por semana').fill('5')
    const stages = page.getByRole('group', { name: 'Etapas da produção' })
    await expect(stages.getByLabel('Etapa 1', { exact: true })).toHaveValue('Em produção')
    await stages.getByLabel('Etapa 1', { exact: true }).fill('Corte')
    await stages.getByRole('button', { name: 'Nova etapa' }).click()
    await stages.getByLabel('Etapa 2', { exact: true }).fill('Acabamento')
    // Envio has its own Salvar on this screen, so this one is the form of "Prazos e sinal".
    await page.locator('form').filter({ hasText: 'Prazos e sinal' }).getByRole('button', { name: 'Salvar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Configurações salvas.' })).toBeVisible()
    await expect(menuLink(page, 'Produção')).toBeVisible()
    // The capacity and the stages are kept after a reload.
    await page.reload()
    await expect(page.getByLabel('Capacidade por semana')).toHaveValue('5')
    await expect(page.getByRole('group', { name: 'Etapas da produção' }).getByLabel('Etapa 1', { exact: true })).toHaveValue('Corte')
    await expect(page.getByRole('group', { name: 'Etapas da produção' }).getByLabel('Etapa 2', { exact: true })).toHaveValue('Acabamento')

    // An order with an item made in-house: nothing to produce before the deposit.
    const api = await apiSession(request, owner.email)
    const table = await seedInHouseItem(api, { name: mesa, priceCents: 120000 }, 6)
    const order = await placeOrderOf(api, [{ itemId: table.id, quantity: 2 }], owner.slug, false)
    expect(order.number).toBe('P-0001')

    await menuLink(page, 'Produção').click()
    await expect(page.getByRole('heading', { name: 'Produção', exact: true })).toBeVisible()
    await expect(page.getByText('Nada para produzir agora.')).toBeVisible()

    // The deposit, by hand, releases the order and the job enters Na fila.
    await menuLink(page, 'Pedidos').click()
    await page.getByRole('link', { name: order.number }).click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
    await page.getByRole('button', { name: 'Registrar pagamento' }).click()
    const payment = page.getByRole('dialog')
    await payment.getByLabel('Forma').selectOption({ label: 'Pix' })
    await payment.getByRole('button', { name: 'Registrar', exact: true }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Pagamento registrado.' })).toBeVisible()
    // On the order screen the item is Na fila, and the board drives it: no move buttons, a way into Produção.
    const itemRow = page.getByRole('row', { name: new RegExp(mesa) })
    await expect(itemRow.getByText('Na fila', { exact: true })).toBeVisible()
    await expect(itemRow.getByText('Produção própria')).toBeVisible()
    await expect(page.getByRole('button', { name: /^Iniciar produção/ })).toHaveCount(0)

    await itemRow.getByRole('link', { name: `Ver em Produção: ${mesa}` }).click()
    await expect(page.getByRole('heading', { name: 'Produção', exact: true })).toBeVisible()
    await expect(page.getByText('Os trabalhos entram na fila quando o cliente paga o sinal.')).toBeVisible()
    for (const title of ['Na fila', 'Corte', 'Acabamento', 'Pronto']) await expect(page.getByRole('heading', { name: new RegExp(`^${title}`) })).toBeVisible()

    const card = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(card.getByRole('link', { name: 'Pedido P-0001' })).toBeVisible()
    await expect(card.getByText(/^Precisa chegar até \d{2}\/\d{2}\/\d{4}$/)).toBeVisible()
    await expect(card.getByText(/^Previsto: \d{2}\/\d{2}\/\d{4}$/)).toBeVisible()
    await expect(card.getByText('Sem responsável')).toBeVisible()

    // Responsável: the owner chooses anyone of the team, here themselves.
    await card.getByRole('button', { name: /^Escolher responsável/ }).click()
    const assignee = page.getByRole('dialog', { name: 'Escolher responsável' })
    await assignee.getByRole('button', { name: /Elisa Prado/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `Elisa Prado é o responsável por ${mesa}.` })).toBeVisible()
    await expect(card.getByText('Responsável: Elisa Prado')).toBeVisible()
    await page.getByLabel('Minhas', { exact: true }).check()
    await expect(page.getByRole('article')).toHaveCount(1)
    await page.getByLabel('Todos', { exact: true }).check()

    // Semanas: the queued units count against the capacity of 5, this week, and the week lists the job.
    await page.getByRole('tab', { name: 'Semanas' }).click()
    await expect(page.getByText('Esta semana', { exact: true })).toHaveCount(1)
    await expect(page.locator('section.week')).toHaveCount(6)
    const thisWeek = page.locator('section.week', { hasText: 'Esta semana' })
    await expect(thisWeek.getByText('2 de 5 unidades')).toBeVisible()
    await expect(thisWeek.getByText(`2× ${mesa} · P-0001`)).toBeVisible()
    await page.getByRole('tab', { name: 'Quadro' }).click()

    // Iniciar: the first stage.
    await card.getByRole('button', { name: /^Iniciar/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `${mesa} em Corte.` })).toBeVisible()
    const corte = page.locator('section.column', { has: page.getByRole('heading', { name: /^Corte/ }) })
    await expect(corte.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()

    // Started, the units still count this week and the week still lists the job.
    await page.getByRole('tab', { name: 'Semanas' }).click()
    await expect(thisWeek.getByText('2 de 5 unidades')).toBeVisible()
    await expect(thisWeek.getByText(`2× ${mesa} · P-0001`)).toBeVisible()
    await page.getByRole('tab', { name: 'Quadro' }).click()

    // The order screen shows the stage the board put the item in.
    await page.getByRole('link', { name: 'Pedido P-0001' }).click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0001' })).toBeVisible()
    await expect(page.getByRole('row', { name: new RegExp(mesa) }).getByText('Corte', { exact: true })).toBeVisible()
    await expect(page.getByRole('row', { name: new RegExp(mesa) }).getByText('Responsável: Elisa Prado')).toBeVisible()
    // Montagem is refused while the item is not ready, and the answer says why.
    await moveOrderTo(page, 'Em montagem')
    await expect(page.getByRole('alert').filter({ hasText: 'Nem todos os itens chegaram e foram conferidos.' })).toBeVisible()

    // Próxima etapa: Acabamento, and the board says so.
    await menuLink(page, 'Produção').click()
    await page.getByRole('article', { name: `2× ${mesa}` }).getByRole('button', { name: /^Mover para Acabamento/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `${mesa} em Acabamento.` })).toBeVisible()
    await menuLink(page, 'Pedidos').click()
    await page.getByRole('link', { name: 'P-0001' }).click()
    await expect(page.getByRole('row', { name: new RegExp(mesa) }).getByText('Acabamento', { exact: true })).toBeVisible()

    // Tudo certo at the last stage: Pronto.
    await menuLink(page, 'Produção').click()
    await page.getByRole('article', { name: `2× ${mesa}` }).getByRole('button', { name: /^Tudo certo/ }).click()
    await expect(page.getByRole('status').filter({ hasText: `${mesa} pronto.` })).toBeVisible()
    const pronto = page.locator('section.column', { has: page.getByRole('heading', { name: /^Pronto/ }) })
    await expect(pronto.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()

    // Hoje counts the week's units.
    await menuLink(page, 'Hoje').click()
    await expect(page.getByRole('link', { name: /Produção desta semana/ })).toContainText('2 de 5 unidades')

    // The item is ready, so the order moves into Montagem, and the item is installed from the order screen.
    await menuLink(page, 'Pedidos').click()
    await page.getByRole('link', { name: 'P-0001' }).click()
    const ready = page.getByRole('row', { name: new RegExp(mesa) })
    await expect(ready.getByText('Pronto', { exact: true })).toBeVisible()
    await moveOrderTo(page, 'Em montagem')
    await expect(page.getByRole('heading', { name: 'Pedido P-0001' }).locator('xpath=..').getByText('Em montagem', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: `Marcar como instalado: ${mesa}` }).click()
    await expect(ready.getByText('Instalado', { exact: true })).toBeVisible()

    // Installed, the job leaves Pronto.
    await menuLink(page, 'Produção').click()
    await expect(page.getByRole('heading', { name: 'Produção', exact: true })).toBeVisible()
    await expect(page.getByText('Nada para produzir agora.')).toBeVisible()
  })
})
