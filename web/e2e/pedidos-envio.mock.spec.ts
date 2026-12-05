import { expect, type Page, test } from '@playwright/test'

import { mockPedidosEnvio, orderUrl } from './pedidos-envio-mock'
import { fillDocument } from './support'

// "Envio" on the order screen and "Calcular frete" in Novo pedido at desktop
// size, against `vite preview` with the API mocked (e2e/pedidos-envio-mock.ts,
// written from docs/api/openapi.yaml), so this spec runs in CI with no stack.
// The phone sizes are in phone-pedidos-envio.mock.spec.ts and the real server
// in milestone 11's stack flow (step 11.14).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Envio on the order screen with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('an Admin buys the label: the CPF is asked only when the carrier needs it, then the label opens in a new tab', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { needsDocument: true })
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Frete: Correios SEDEX')).toBeVisible()
    await envio.getByRole('button', { name: 'Comprar etiqueta' }).click()
    const dialog = page.getByRole('dialog', { name: 'Comprar etiqueta' })
    await expect(dialog.getByText('O valor sai do saldo da loja no Melhor Envio.')).toBeVisible()
    await expect(dialog.getByLabel('CPF de quem recebe')).toBeHidden()

    await dialog.getByRole('button', { name: 'Comprar etiqueta' }).click()
    await expect(dialog.getByLabel('CPF de quem recebe')).toBeVisible()
    await expect(dialog.getByText('Ele vai só para o Melhor Envio; o Encomendo não guarda.')).toBeVisible()
    await dialog.getByLabel('CPF de quem recebe').fill('529.982.247-25')
    await dialog.getByRole('button', { name: 'Comprar etiqueta' }).click()

    await expect(dialog.getByText('Etiqueta comprada. Imprima e cole no pacote.')).toBeVisible()
    expect(mock.labels.at(-1)).toEqual({ recipientDocument: '52998224725' })
    const popup = page.waitForEvent('popup')
    await dialog.getByRole('button', { name: 'Imprimir etiqueta' }).click()
    expect((await popup).url()).toContain('sandbox.melhorenvio.test')
    await dialog.getByRole('button', { name: 'Fechar' }).click()
    await expect(envio.getByText('Etiqueta pronta para imprimir')).toBeVisible()
    await expect(envio.getByRole('button', { name: 'Comprar etiqueta' })).toHaveCount(0)
  })

  test('only the Dono sees the label\'s cost', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'owner', shipments: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', kind: 'label', state: 'generated', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', events: [], createdAt: '2026-12-03T13:00:00Z', labelCost: { cents: 2890, currency: 'BRL' } }] })
    await page.goto(orderUrl)
    await expect(page.getByRole('region', { name: 'Envio' }).getByText('Custo da etiqueta: R$ 28,90')).toBeVisible()

    const admin = await page.context().newPage()
    await mockPedidosEnvio(admin, { role: 'admin', shipments: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', kind: 'label', state: 'generated', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', events: [], createdAt: '2026-12-03T13:00:00Z' }] })
    await admin.goto(orderUrl)
    await expect(admin.getByRole('region', { name: 'Envio' }).getByText('Etiqueta pronta para imprimir')).toBeVisible()
    await expect(admin.getByText('Custo da etiqueta')).toHaveCount(0)
  })

  test('only the Dono sees "Remuneração por postagem" and "Ganho no frete" (ADR 0040)', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'owner', shipments: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', kind: 'label', state: 'generated', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', events: [], createdAt: '2026-12-03T13:00:00Z', labelCost: { cents: 2890, currency: 'BRL' } }] })
    await page.goto(orderUrl)
    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Remuneração por postagem: R$ 5,30')).toBeVisible()
    await expect(envio.getByText('Ganho no frete: R$ 6,10')).toBeVisible()

    const admin = await page.context().newPage()
    await mockPedidosEnvio(admin, { role: 'admin', shipments: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', kind: 'label', state: 'generated', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', events: [], createdAt: '2026-12-03T13:00:00Z' }] })
    await admin.goto(orderUrl)
    await expect(admin.getByRole('region', { name: 'Envio' }).getByText('Etiqueta pronta para imprimir')).toBeVisible()
    await expect(admin.getByText('Remuneração por postagem')).toHaveCount(0)
    await expect(admin.getByText('Ganho no frete')).toHaveCount(0)
  })

  test('Informar código de rastreio saves the code, which can be copied and opened on the carrier\'s site', async ({ page, context }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    const mock = await mockPedidosEnvio(page, { role: 'staff', carrierFreight: false })
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByRole('button', { name: 'Comprar etiqueta' })).toHaveCount(0)
    await envio.getByRole('button', { name: 'Informar código de rastreio' }).click()
    const dialog = page.getByRole('dialog', { name: 'Informar código de rastreio' })
    await dialog.getByLabel('Transportadora').selectOption('correios')
    await dialog.getByLabel('Código de rastreio').fill('aa123456789br')
    await dialog.getByRole('button', { name: 'Salvar' }).click()

    await expect(envio.getByText('Código de rastreio salvo.')).toBeVisible()
    expect(mock.codes.at(-1)).toEqual({ tracking: { carrier: 'correios', trackingCode: 'aa123456789br' }, version: 1 })
    await expect(envio.getByText('AA123456789BR')).toBeVisible()
    await envio.getByRole('button', { name: 'Copiar código' }).click()
    await expect(envio.getByText('Código copiado.')).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('AA123456789BR')
    await expect(envio.getByRole('link', { name: 'Abrir site da transportadora' })).toHaveAttribute('href', 'https://rastreamento.correios.com.br/')
    await expect(envio.getByRole('button', { name: 'Enviar código pelo WhatsApp' })).toBeVisible()
  })

  test('"Marcar como entregue" takes the optional carrier and code, and offers the code on WhatsApp', async ({ page }) => {
    const mock = await mockPedidosEnvio(page)
    await page.goto(orderUrl)

    // Enviado is the next step of a carrier order in Pronto (ADR 0041); handing it over by hand is behind "Outros status".
    await expect(page.getByRole('button', { name: 'Mover para Enviado' })).toBeVisible()
    await page.getByRole('button', { name: 'Outros status' }).click()
    await page.getByRole('button', { name: 'Mover para Entregue' }).click()
    const dialog = page.getByRole('dialog', { name: 'Como o pedido foi entregue?' })
    await expect(dialog.getByText('Opcional. Com o código, o cliente acompanha a entrega pelo link do pedido.')).toBeVisible()
    await dialog.getByLabel('Transportadora').selectOption('correios')
    await dialog.getByLabel('Código de rastreio').fill('AA123456789BR')
    await dialog.getByRole('button', { name: 'Mover para Entregue' }).click()

    await expect(page.getByText('Pedido entregue.')).toBeVisible()
    expect(mock.advances.at(-1)).toMatchObject({ to: 'entregue', handover: 'delivery', shipment: { carrier: 'correios', trackingCode: 'AA123456789BR' } })
    await expect(page.getByRole('region', { name: 'Envio' }).getByRole('button', { name: 'Enviar código pelo WhatsApp' })).toBeVisible()
  })
})

test.describe('"Enviado" on the order screen with the API mocked (ADR 0041)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  const header = (page: Page) => page.locator('.header .enc-status-badge')

  test('a carrier order in Pronto says what marks it as Enviado, and refuses the move until it has a code', async ({ page }) => {
    const mock = await mockPedidosEnvio(page)
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Informe o código de rastreio ou compre a etiqueta para marcar como Enviado.')).toBeVisible()
    await page.getByRole('button', { name: 'Mover para Enviado' }).click()
    await expect(page.getByText('Informe o código de rastreio ou compre a etiqueta antes.')).toBeVisible()
    expect(mock.advances.at(-1)).toEqual({ to: 'enviado', version: 1 })
    await expect(header(page)).toHaveText('Pronto')
  })

  test('typing the code moves the order to Enviado, with the truck on its badge, and the hint goes away', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'staff' })
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await envio.getByRole('button', { name: 'Informar código de rastreio' }).click()
    const dialog = page.getByRole('dialog', { name: 'Informar código de rastreio' })
    await dialog.getByLabel('Transportadora').selectOption('correios')
    await dialog.getByLabel('Código de rastreio').fill('AA123456789BR')
    await dialog.getByRole('button', { name: 'Salvar' }).click()

    await expect(envio.getByText('Código de rastreio salvo.')).toBeVisible()
    await expect(header(page)).toHaveText('Enviado')
    await expect(header(page).locator('svg.tabler-icon-truck')).toBeVisible()
    await expect(envio.getByText('para marcar como Enviado')).toHaveCount(0)
    // A Funcionário may not confirm the delivery by hand: the API leaves the move out.
    await expect(page.getByRole('button', { name: 'Mover para Entregue' })).toHaveCount(0)
  })

  test('an Admin confirms the delivery of an Enviado order at once, with no question', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { statusKey: 'enviado', shipments: [{ id: '0190f3c4-5e1a-7b2c-8d3e-000000000902', kind: 'typed', state: 'posted', carrier: 'correios', carrierName: 'Correios', events: [], createdAt: '2026-12-03T14:00:00Z', tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/', siteHasCode: false } }] })
    await page.goto(orderUrl)

    await expect(header(page)).toHaveText('Enviado')
    await page.getByRole('button', { name: 'Mover para Entregue' }).click()

    await expect(header(page)).toHaveText('Entregue')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(mock.advances.at(-1)).toEqual({ to: 'entregue', handover: 'delivery', version: 1 })
  })

  test('Hoje lists what the carrier did, as every entry: the order, the customer and "Abrir pedido"', async ({ page }) => {
    await mockPedidosEnvio(page, { statusKey: 'enviado', needs: ['carrier_delivered', 'carrier_undelivered', 'shipped_long'] })
    await page.goto('/hoje')

    const needs = page.locator('#needs-you-list li')
    await expect(needs).toHaveCount(3)
    await expect(needs.nth(0)).toContainText('P-0231 João Pereira Entregue pela transportadora, mas ainda em Enviado.')
    await expect(needs.nth(1)).toContainText('P-0231 João Pereira Não entregue pela transportadora.')
    await expect(needs.nth(2)).toContainText('P-0231 João Pereira Enviado há 9 dias: confira a entrega.')
    await expect(needs.nth(2).getByText('Abrir pedido')).toBeVisible()
  })
})

test.describe('"Calcular frete" in Novo pedido with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the options come cheapest first, one fills "Frete", and the order is saved with it', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { role: 'admin' })
    await page.goto('/pedidos/novo')

    await page.getByLabel('Buscar cliente').fill('Joã')
    await page.getByRole('button', { name: /João Pereira/ }).click()
    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).click()
    await page.getByLabel('Entrega', { exact: true }).check()
    await page.getByLabel('Endereço').selectOption({ label: 'Casa: Rua das Palmeiras, 120' })

    await page.getByRole('button', { name: 'Calcular frete' }).click()
    const options = page.getByRole('group', { name: 'Calcular frete' }).locator('label.option')
    await expect(options).toHaveCount(3)
    await expect(options.nth(0)).toContainText('Entrega local')
    await expect(options.nth(0)).toContainText('Grátis')
    await expect(options.nth(0)).toContainText('Chega no dia em que é enviado')
    await expect(options.nth(2)).toContainText('Chega em até 2 dias úteis depois de enviado')
    expect(mock.shippingQuotes.at(-1)).toMatchObject({ cep: '69057000', state: 'AM' })

    await options.nth(2).getByRole('radio').check()
    await expect(page.getByLabel('Frete', { exact: true })).toHaveValue('35,00')
    await expect(page.getByText('Frete por Correios SEDEX')).toBeVisible()
    await expect(page.getByText('O frete não entra no sinal.')).toBeVisible()

    await page.getByLabel('Frete', { exact: true }).fill('30,00')
    await expect(page.getByText('Frete ajustado: a cotação era R$ 35,00.')).toBeVisible()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Pedido P-0231 criado.')).toBeVisible()
    expect(mock.creates.at(-1)?.terms).toMatchObject({ freightCents: 3000, shippingOptionId: 'me:sedex', shippingPriceCents: 3500 })
  })
})

test.describe('the CPF or CNPJ of the client with the API mocked (ADR 0042)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('a customer with a document shows it read-only, and the order is saved with no document of its own', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { role: 'admin' })
    await page.goto('/pedidos/novo')

    await page.getByLabel('Buscar cliente').fill('Joã')
    await page.getByRole('button', { name: /João Pereira/ }).click()
    await expect(page.getByText('CPF 529.982.247-25')).toBeVisible()
    await expect(page.getByRole('group', { name: 'CPF ou CNPJ' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).click()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()

    await expect(page.getByText('Pedido P-0231 criado.')).toBeVisible()
    expect(mock.creates.at(-1)).toMatchObject({ customerId: expect.any(String) })
    expect(mock.creates.at(-1)).not.toHaveProperty('document')
  })

  test('a customer without one is asked for it, with the hint, and the order carries it', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { role: 'admin', customerHasDocument: false })
    await page.goto('/pedidos/novo')

    await page.getByLabel('Buscar cliente').fill('Joã')
    await page.getByRole('button', { name: /João Pereira/ }).click()
    await expect(page.getByText('Este cliente ainda não tem CPF ou CNPJ.')).toBeVisible()
    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).click()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Informe o CPF ou o CNPJ.')).toBeVisible()
    expect(mock.creates).toHaveLength(0)

    await fillDocument(page, '11.222.333/0001-81', 'cnpj')
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Pedido P-0231 criado.')).toBeVisible()
    expect(mock.creates.at(-1)).toMatchObject({ document: { kind: 'cnpj', value: '11222333000181' } })
  })

  test('the order shows its document and the note of another one, and the label never asks the CPF', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { role: 'admin', needsDocument: true, orderDocument: 'differs' })
    await page.goto(orderUrl)

    await expect(page.getByText('CPF 529.982.247-25')).toBeVisible()
    await expect(page.getByText('O documento deste pedido não é o do cadastro do cliente.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Conferir cadastro em Clientes' })).toBeVisible()
    await page.getByRole('region', { name: 'Envio' }).getByRole('button', { name: 'Comprar etiqueta' }).click()
    const dialog = page.getByRole('dialog', { name: 'Comprar etiqueta' })
    await expect(dialog.getByLabel('CPF de quem recebe')).toHaveCount(0)
    await dialog.getByRole('button', { name: 'Comprar etiqueta' }).click()
    await expect(dialog.getByText('Etiqueta comprada.')).toBeVisible()
    expect(mock.labels.at(-1)).not.toHaveProperty('recipientDocument')
  })
})

