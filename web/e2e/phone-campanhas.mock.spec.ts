import { expect, test } from '@playwright/test'

import { mockCampanhas } from './campanhas-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Anúncios › Campanhas de WhatsApp at phone size (ADR 0029, 0043), in the `phone`
// project of playwright.config.ts: 390 x 844, touch. Like campanhas.mock.spec.ts it
// runs against `vite preview` with the API mocked (e2e/campanhas-mock.ts). Nothing
// may scroll sideways, every control a thumb hits is 48 px tall, the tabs scroll
// sideways inside their own row, the list is made of cards, and the buttons of
// every sheet stay at the bottom of the screen.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('WhatsApp campaigns at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('"WhatsApp para campanhas" fits the screen, connects with a thumb-sized button and shows the lines', async ({ page }) => {
    const mock = await mockCampanhas(page, { connected: false })
    await page.goto('/configuracoes')

    const card = page.getByRole('region', { name: 'WhatsApp para campanhas' })
    await card.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    const connect = card.getByRole('button', { name: 'Conectar o WhatsApp' })
    await expectThumbSized(48, connect)
    await connect.click()
    await expect(card.getByText('WhatsApp conectado.')).toBeVisible()
    expect(mock.completes).toHaveLength(1)
    await expect(card).toContainText('Pagamento na Meta')
    await expect(card).toContainText('Cadastrado')
    await expectNoSideScroll(page)
    await expectThumbSized(48, card.getByRole('button', { name: 'Desconectar' }))

    await card.getByRole('button', { name: 'Desconectar' }).click()
    const sheet = await expectSheetFits(page, 'Desconectar o WhatsApp?', ['Desconectar', 'Voltar'])
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Desconectar' }), sheet.getByRole('button', { name: 'Voltar' }))
  })

  test('the drawer leads to Anúncios, whose tabs sit in one row and lead to the campaigns', async ({ page }) => {
    await mockCampanhas(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Anúncios', exact: true }).click()

    const tabs = page.getByRole('navigation', { name: 'Seções de Anúncios' })
    await expect(tabs).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, tabs.getByRole('link', { name: 'Anúncios' }), tabs.getByRole('link', { name: 'Campanhas de WhatsApp' }))
    await tabs.getByRole('link', { name: 'Campanhas de WhatsApp' }).click()
    await expect(page.getByText('Mensagens de novidades para quem pediu para receber.')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Novo modelo' }).first(), page.getByRole('button', { name: 'Nova campanha' }).first())
  })

  test('"Novo modelo" is a sheet with its buttons at the bottom, and the preview and the button choices fit', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/anuncios/campanhas')
    await page.getByRole('button', { name: 'Novo modelo' }).first().click()

    const sheet = await expectSheetFits(page, 'Novo modelo', ['Enviar para análise', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('Nome do modelo'), sheet.getByLabel('Mensagem'), sheet.getByRole('button', { name: 'Inserir primeiro nome' }), sheet.getByLabel('Botão (opcional)'), sheet.getByRole('button', { name: 'Enviar para análise' }), sheet.getByRole('button', { name: 'Cancelar' }))
    await sheet.getByLabel('Nome do modelo').fill('Ofertas de dezembro')
    await sheet.getByLabel('Mensagem').fill('Oi, ! Tem oferta nova na loja.')
    await sheet.getByLabel('Mensagem').evaluate((area: HTMLTextAreaElement) => area.setSelectionRange(4, 4))
    await sheet.getByRole('button', { name: 'Inserir primeiro nome' }).click()
    await sheet.getByLabel('Botão (opcional)').selectOption('kit')
    await sheet.getByRole('button', { name: 'Buscar kit' }).click()
    const picker = await expectSheetFits(page, 'Buscar kit', ['Fechar'])
    await picker.getByRole('button', { name: /Kit Verão/ }).click()
    await expect(sheet).toContainText('Kit escolhido')
    await expectNoSideScroll(page)
    await sheet.getByRole('region', { name: 'Como a pessoa vê' }).scrollIntoViewIfNeeded()
    await expect(sheet.getByRole('region', { name: 'Como a pessoa vê' })).toContainText('Oi, Maria! Tem oferta nova na loja.')
    await expectNoSideScroll(page)

    await sheet.getByRole('button', { name: 'Enviar para análise' }).click()
    await expect(page.getByText('Modelo enviado. A Meta vai analisar antes do primeiro envio.')).toBeVisible()
    expect(mock.templateCreates[0]?.body).toMatchObject({ button: { label: 'Ver na loja', target: { kind: 'kit' } } })
    await expectNoSideScroll(page)
  })

  test('"Nova campanha" is one column with thumb-sized choices, a count that fits and a confirmation sheet', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/anuncios/campanhas/nova')

    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Nome da campanha'), page.getByRole('radio', { name: 'Kits de verão' }), page.getByRole('radio', { name: 'Todos que aceitaram receber novidades' }), page.getByRole('radio', { name: /Clientes com pedido nos últimos/ }), page.getByRole('radio', { name: 'Interessados' }), page.getByRole('button', { name: 'Enviar campanha' }), page.getByRole('button', { name: 'Salvar rascunho' }))
    await page.getByLabel('Nome da campanha').fill('Verão')
    await page.getByRole('radio', { name: 'Kits de verão' }).check()
    await page.getByRole('radio', { name: /Clientes com pedido nos últimos/ }).check()
    await expectThumbSized(48, page.getByRole('textbox', { name: 'Dias' }))
    await page.getByRole('textbox', { name: 'Dias' }).fill('30')
    await expect(page.getByText('11 pessoas vão receber.')).toBeVisible()
    await expectNoSideScroll(page)
    // The count and the cost are read in the review, right above "Enviar campanha".
    const review = page.getByRole('region', { name: 'Revise antes de enviar' })
    await expect(review).toContainText('Custo estimado')
    const [countBox, sendBox] = [await review.getByText('11 pessoas vão receber.').boundingBox(), await review.getByRole('button', { name: 'Enviar campanha' }).boundingBox()]
    expect(countBox !== null && sendBox !== null && countBox.y < sendBox.y).toBe(true)

    await page.getByRole('button', { name: 'Enviar campanha' }).click()
    const confirm = await expectSheetFits(page, 'Enviar a campanha?', ['Enviar', 'Voltar'])
    await expect(confirm).toContainText('Enviar para 11 pessoas?')
    await expectThumbSized(48, confirm.getByRole('button', { name: 'Enviar', exact: true }), confirm.getByRole('button', { name: 'Voltar' }))
    await confirm.getByRole('button', { name: 'Enviar', exact: true }).click()

    await expect(page.getByText('Enviando: 4 de 11.')).toBeVisible()
    expect(mock.sends).toHaveLength(1)
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Cancelar envio' }))
    // The counts are two to a row, with nothing wider than the screen.
    const results = page.getByRole('region', { name: 'Resultados' })
    await results.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expect(results.locator('.counts > div', { hasText: 'Pediram para parar' })).toBeVisible()
  })

  test('the list of campaigns is cards, each with its status and counts', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/anuncios/campanhas/nova')
    await page.getByLabel('Nome da campanha').fill('Verão')
    await page.getByRole('radio', { name: 'Kits de verão' }).check()
    await page.getByRole('radio', { name: 'Todos que aceitaram receber novidades' }).check()
    await expect(page.getByText('11 pessoas vão receber.')).toBeVisible()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Rascunho salvo.')).toBeVisible()
    expect(mock.campaigns).toHaveLength(1)

    await page.getByRole('navigation', { name: 'Seções de Anúncios' }).getByRole('link', { name: 'Campanhas de WhatsApp' }).click()
    const first = page.getByRole('link', { name: 'Verão' })
    await expect(first).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, first)
    const card = page.locator('tbody tr').first()
    expect(await card.evaluate((row) => getComputedStyle(row).display)).not.toBe('table-row')
    await expect(card).toContainText('Rascunho')
    await expect(card.locator('td[data-label="Quem recebe"]')).toBeVisible()
    await expect(card).toContainText('Todos que aceitaram')
  })

  test('the Funcionário reads the campaign\'s page with no button and nothing sideways', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/anuncios/campanhas/nova')
    await page.getByLabel('Nome da campanha').fill('Verão')
    await page.getByRole('radio', { name: 'Kits de verão' }).check()
    await page.getByRole('radio', { name: 'Todos que aceitaram receber novidades' }).check()
    await expect(page.getByText('11 pessoas vão receber.')).toBeVisible()
    await page.getByRole('button', { name: 'Enviar campanha' }).click()
    await page.getByRole('dialog', { name: 'Enviar a campanha?' }).getByRole('button', { name: 'Enviar', exact: true }).click()
    await expect(page.getByText('Enviando: 4 de 11.')).toBeVisible()
    const href = new URL(page.url()).pathname

    // The same store, now seen by a role that only reads.
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await mockCampanhas(page, { role: 'staff' }).then((other) => {
      other.campaigns.push(...mock.campaigns)
    })
    await page.goto(href)

    await expect(page.getByRole('heading', { name: 'Verão', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Cancelar envio' })).toHaveCount(0)
    await expectNoSideScroll(page)
  })

  test('"Novidades pelo WhatsApp" in the customer\'s sheet has thumb-sized buttons and an inline question that fits', async ({ page }) => {
    await mockCampanhas(page)
    await page.goto('/clientes')
    await page.getByRole('link', { name: 'Ana Souza' }).click()

    const sheet = await expectSheetFits(page, 'Cliente', ['Salvar', 'Cancelar'])
    const section = sheet.getByRole('region', { name: 'Novidades pelo WhatsApp' })
    await section.scrollIntoViewIfNeeded()
    await expect(section).toContainText('Recebe novidades pelo WhatsApp desde 01/12/2026.')
    await expectThumbSized(48, section.getByRole('button', { name: 'Parar de enviar' }), section.getByRole('button', { name: 'Ver histórico' }))
    await section.getByRole('button', { name: 'Parar de enviar' }).click()
    const ask = section.getByRole('group', { name: 'Parar de enviar' })
    await expectThumbSized(48, ask.getByRole('button', { name: 'Parar de enviar' }), ask.getByRole('button', { name: 'Voltar' }))
    await expectNoSideScroll(page)
    await ask.getByRole('button', { name: 'Parar de enviar' }).click()
    await expect(section).toContainText('Envio de novidades parado.')
    await section.getByRole('button', { name: 'Ver histórico' }).click()
    await expectNoSideScroll(page)
  })
})
