import { expect, test } from '@playwright/test'

import { mockPedidosEnvio, orderUrl } from './pedidos-envio-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, fillDocument } from './support'

// "Envio" on the order screen and "Calcular frete" in Novo pedido at phone size
// (ADR 0029), in the `phone` project of playwright.config.ts: 390 x 844, touch.
// Like pedidos-envio.mock.spec.ts it runs against `vite preview` with the API
// mocked (e2e/pedidos-envio-mock.ts). Nothing may scroll sideways, every
// control a thumb hits is 48 px tall, and the dialogs are full-screen sheets
// with their buttons in the sticky footer.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const label = { id: '0190f3c4-5e1a-7b2c-8d3e-000000000901', kind: 'label', state: 'posted', carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', createdAt: '2026-12-03T13:00:00Z', events: [{ kind: 'posted', at: '2026-12-03T13:30:00Z' }], tracking: { carrier: 'correios', carrierName: 'Correios', trackingCode: 'AA123456789BR', site: 'https://rastreamento.correios.com.br/', siteHasCode: false }, labelCost: { cents: 2890, currency: 'BRL' } }

test.describe('Envio at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the Envio block fits: the code, its actions, the events, the cost and the Dono\'s frete figures, one under the other', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'owner', statusKey: 'entregue', shipments: [label] })
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Código de rastreio:')).toBeVisible()
    await expect(envio.getByText('Postado em 03/12/2026')).toBeVisible()
    await expect(envio.getByText('Custo da etiqueta: R$ 28,90')).toBeVisible()
    await expect(envio.getByText('Remuneração por postagem: R$ 5,30')).toBeVisible()
    await expect(envio.getByText('Ganho no frete: R$ 6,10')).toBeVisible()
    await envio.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, envio.getByRole('button', { name: 'Copiar código' }), envio.getByRole('link', { name: 'Abrir site da transportadora' }), envio.getByRole('button', { name: 'Informar código de rastreio' }))
  })

  test('with three actions, a label keeps them behind "Mais ações"', async ({ page }) => {
    await mockPedidosEnvio(page, { shipments: [{ ...label, state: 'generated', labelCost: undefined }] })
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByRole('button', { name: 'Imprimir etiqueta' })).toBeHidden()
    await envio.getByRole('button', { name: 'Mais ações' }).click()
    await expectThumbSized(48, envio.getByRole('button', { name: 'Imprimir etiqueta' }), envio.getByRole('button', { name: 'Cancelar etiqueta' }), envio.getByRole('button', { name: 'Enviar código pelo WhatsApp' }))
    await expectNoSideScroll(page)
  })

  test('"Comprar etiqueta" is a sheet whose buttons stay in reach, and the CPF field fits', async ({ page }) => {
    await mockPedidosEnvio(page, { needsDocument: true })
    await page.goto(orderUrl)

    await page.getByRole('region', { name: 'Envio' }).getByRole('button', { name: 'Comprar etiqueta' }).click()
    const sheet = await expectSheetFits(page, 'Comprar etiqueta', ['Comprar etiqueta', 'Voltar'])
    await sheet.getByRole('button', { name: 'Comprar etiqueta' }).click()
    await expect(sheet.getByLabel('CPF de quem recebe')).toBeVisible()
    await expectThumbSized(48, sheet.getByLabel('CPF de quem recebe'), sheet.getByLabel('Chave da nota fiscal'), sheet.getByRole('button', { name: 'Comprar etiqueta' }), sheet.getByRole('button', { name: 'Voltar' }))
    await expectNoSideScroll(page)
  })

  test('"Como o pedido foi entregue?" with the carrier and code is a sheet that fits', async ({ page }) => {
    await mockPedidosEnvio(page)
    await page.goto(orderUrl)

    await page.getByRole('button', { name: 'Outros status' }).click()
    await page.getByRole('button', { name: 'Mover para Entregue' }).click()
    const sheet = await expectSheetFits(page, 'Como o pedido foi entregue?', ['Mover para Entregue', 'Voltar'])
    await expectThumbSized(48, sheet.getByLabel('Transportadora'), sheet.getByLabel('Código de rastreio'), sheet.getByRole('button', { name: 'Mover para Entregue' }))
  })

  test('"Calcular frete": the options are cards one under the other, and nothing scrolls sideways', async ({ page }) => {
    await mockPedidosEnvio(page)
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
    await options.nth(1).scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    for (const index of [0, 1, 2]) {
      const box = await options.nth(index).boundingBox()
      expect(box?.height ?? 0).toBeGreaterThanOrEqual(48)
      expect(box?.x ?? -1).toBeGreaterThanOrEqual(0)
      expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(390)
    }
    await options.nth(2).getByRole('radio').check()
    await expect(page.getByText('Frete por Correios SEDEX')).toBeVisible()
    await expectThumbSized(48, page.getByRole('button', { name: 'Calcular frete' }), page.getByLabel('Frete', { exact: true }))
  })
})

test.describe('"Enviado" at phone size, with the API mocked (ADR 0041)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the hint, the next step and the guard message fit, and the next step is a thumb-sized button', async ({ page }) => {
    await mockPedidosEnvio(page)
    await page.goto(orderUrl)

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Informe o código de rastreio ou compre a etiqueta para marcar como Enviado.')).toBeVisible()
    await expectThumbSized(48, page.getByRole('button', { name: 'Mover para Enviado' }))
    await page.getByRole('button', { name: 'Mover para Enviado' }).click()
    await expect(page.getByText('Informe o código de rastreio ou compre a etiqueta antes.')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('an Enviado order shows its badge and the delivery confirmation, nothing sideways', async ({ page }) => {
    await mockPedidosEnvio(page, { statusKey: 'enviado', shipments: [label] })
    await page.goto(orderUrl)

    await expect(page.locator('.header .enc-status-badge')).toHaveText('Enviado')
    await expect(page.locator('.header .enc-status-badge svg.tabler-icon-truck')).toBeVisible()
    await expectThumbSized(48, page.getByRole('button', { name: 'Mover para Entregue' }))
    await expectNoSideScroll(page)
  })

  test('Hoje lists the carrier entries, one under the other, with a thumb-sized way in', async ({ page }) => {
    await mockPedidosEnvio(page, { statusKey: 'enviado', needs: ['carrier_delivered', 'carrier_undelivered', 'shipped_long'] })
    await page.goto('/hoje')

    const needs = page.locator('#needs-you-list li')
    await expect(needs).toHaveCount(3)
    await expect(needs.nth(0)).toContainText('Entregue pela transportadora, mas ainda em Enviado.')
    await expect(needs.nth(2)).toContainText('Enviado há 9 dias: confira a entrega.')
    await expectThumbSized(48, needs.nth(0).getByRole('link'), needs.nth(1).getByRole('link'))
    await expectNoSideScroll(page)
  })
})

test.describe('the CPF or CNPJ of the client at phone size, with the API mocked (ADR 0042)', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Novo pedido asks a customer without a document, one control under the other, 48 px tall, nothing sideways', async ({ page }) => {
    const mock = await mockPedidosEnvio(page, { role: 'admin', customerHasDocument: false })
    await page.goto('/pedidos/novo')

    await page.getByLabel('Buscar cliente').fill('Joã')
    await page.getByRole('button', { name: /João Pereira/ }).click()
    const pair = page.getByRole('group', { name: 'CPF ou CNPJ' })
    await expect(pair).toBeVisible()
    await expect(pair.getByText('Este cliente ainda não tem CPF ou CNPJ.')).toBeVisible()
    await expectThumbSized(48, pair.getByRole('radio', { name: 'CPF', exact: true }), pair.getByRole('radio', { name: 'CNPJ', exact: true }), pair.getByRole('textbox', { name: 'CPF', exact: true }))
    await expectNoSideScroll(page)

    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).click()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(pair.getByText('Informe o CPF ou o CNPJ.')).toBeVisible()
    await expectNoSideScroll(page)

    await fillDocument(page, '529.982.247-25')
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Pedido P-0231 criado.')).toBeVisible()
    expect(mock.creates.at(-1)).toMatchObject({ document: { kind: 'cpf', value: '52998224725' } })
  })

  test('a new customer asks Nome, WhatsApp and CPF ou CNPJ', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'admin' })
    await page.goto('/pedidos/novo')
    await page.getByRole('button', { name: 'Novo cliente' }).click()
    const pair = page.getByRole('group', { name: 'CPF ou CNPJ' })
    await expect(pair).toBeVisible()
    await expectThumbSized(48, page.getByLabel('Nome', { exact: true }), page.getByLabel('WhatsApp', { exact: true }), pair.getByRole('radio', { name: 'CNPJ', exact: true }))
    await expectNoSideScroll(page)
  })

  test('the order screen shows the document and the note of another one', async ({ page }) => {
    await mockPedidosEnvio(page, { role: 'admin', orderDocument: 'differs' })
    await page.goto(orderUrl)
    await expect(page.getByText('CPF 529.982.247-25')).toBeVisible()
    await expect(page.getByText('O documento deste pedido não é o do cadastro do cliente.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Conferir cadastro em Clientes' })).toBeVisible()
    await expectNoSideScroll(page)
  })
})

