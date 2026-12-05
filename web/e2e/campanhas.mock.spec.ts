import { expect, test } from '@playwright/test'

import { mockCampanhas } from './campanhas-mock'

// Anúncios › Campanhas de WhatsApp at desktop size (ADR 0043, phase 5): the
// WhatsApp account of Configurações with Meta's popup (the SDK is faked), then
// templates → campaign → send → results. Against `vite preview` with the API
// mocked (e2e/campanhas-mock.ts, written from docs/api/openapi.yaml), so this
// spec runs in CI with no stack. The phone sizes are in phone-campanhas.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('WhatsApp campaigns with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('"WhatsApp para campanhas" connects through Meta\'s popup, shows the account and disconnects', async ({ page }) => {
    const sdkRequests: string[] = []
    page.on('request', (request) => {
      if (request.url().includes('connect.facebook.net')) sdkRequests.push(request.url())
    })
    const mock = await mockCampanhas(page, { connected: false })
    await page.goto('/configuracoes')

    const card = page.getByRole('region', { name: 'WhatsApp para campanhas' })
    await expect(card.getByRole('heading', { name: 'WhatsApp para campanhas', level: 3 })).toBeVisible()
    await expect(card).toContainText('Conecte o WhatsApp da loja para enviar campanhas de novidades a quem pediu para receber.')
    await expect(card).toContainText('A Meta cobra cada mensagem entregue na conta do WhatsApp da loja, cerca de R$ 0,32 por mensagem. O Encomendo não cobra nada pelas campanhas.')
    // Meta's script is not asked for before the click, and never on the store page.
    expect(sdkRequests).toEqual([])

    await card.getByRole('button', { name: 'Conectar o WhatsApp' }).click()
    await expect(card.getByText('WhatsApp conectado.')).toBeVisible()
    expect(sdkRequests).toHaveLength(1)
    expect(mock.signups).toBe(1)
    expect(mock.completes).toEqual([{ state: 'state-1', code: 'code-1', wabaId: 'waba-1', phoneNumberId: 'phone-1' }])
    await expect(card.getByText('(92) 99123-4567')).toBeVisible()
    await expect(card.getByText('Alta RPM', { exact: true })).toBeVisible()
    await expect(card).toContainText('250 pessoas por dia')
    await expect(card).toContainText('Este número continua no app WhatsApp Business. As respostas às campanhas chegam lá.')
    const options = await page.evaluate(() => (window as unknown as { __facebookLogin: Record<string, unknown> }).__facebookLogin)
    expect(options).toMatchObject({ config_id: 'cfg-1', response_type: 'code', override_default_response_type: true })

    await card.getByRole('button', { name: 'Desconectar' }).click()
    await page.getByRole('dialog', { name: 'Desconectar o WhatsApp?' }).getByRole('button', { name: 'Desconectar' }).click()
    await expect(card.getByText('WhatsApp desconectado.')).toBeVisible()
    expect(mock.disconnects).toBe(1)
  })

  test('says so when Meta\'s window is closed, held back or answers from another origin', async ({ page }) => {
    const mock = await mockCampanhas(page, { connected: false })
    await page.goto('/configuracoes')
    const card = page.getByRole('region', { name: 'WhatsApp para campanhas' })

    await page.evaluate(() => ((window as unknown as { __facebook: string }).__facebook = 'cancel'))
    await card.getByRole('button', { name: 'Conectar o WhatsApp' }).click()
    await expect(card.getByText('A conexão com o WhatsApp foi cancelada.')).toBeVisible()

    await page.evaluate(() => ((window as unknown as { __facebook: string }).__facebook = 'blocked'))
    await card.getByRole('button', { name: 'Conectar o WhatsApp' }).click()
    await expect(card.getByText('O navegador bloqueou a janela da Meta. Permita janelas deste site e tente de novo.')).toBeVisible()

    // A message from another origin is not Meta's: nothing is finished.
    await page.evaluate(() => ((window as unknown as { __facebook: string }).__facebook = 'foreign'))
    await card.getByRole('button', { name: 'Conectar o WhatsApp' }).click()
    await expect(card.getByText('Termine a conexão na janela da Meta.')).toBeVisible()
    expect(mock.completes).toEqual([])
  })

  test('the Admin and the Funcionário read the account with no buttons', async ({ page }) => {
    await mockCampanhas(page, { role: 'staff' })
    await page.goto('/configuracoes')

    const card = page.getByRole('region', { name: 'WhatsApp para campanhas' })
    await expect(card).toContainText('(92) 99123-4567')
    await expect(card.getByRole('button')).toHaveCount(0)
  })

  test('is not offered while the server has WhatsApp campaigns off: no section, no tab', async ({ page }) => {
    await mockCampanhas(page, { off: true })
    await page.goto('/configuracoes')
    await expect(page.getByRole('heading', { name: 'Anúncios', level: 2 })).toBeVisible()
    await expect(page.getByRole('region', { name: 'WhatsApp para campanhas' })).toHaveCount(0)

    await page.goto('/anuncios')
    await expect(page.getByRole('heading', { name: 'Anúncios', level: 1 })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Seções de Anúncios' })).toHaveCount(0)
  })

  test('Anúncios has two tabs, and the second opens the list of campaigns and the templates', async ({ page }) => {
    await mockCampanhas(page)
    await page.goto('/anuncios')

    const tabs = page.getByRole('navigation', { name: 'Seções de Anúncios' })
    await expect(tabs.getByRole('link', { name: 'Anúncios' })).toHaveAttribute('aria-current', 'page')
    await tabs.getByRole('link', { name: 'Campanhas de WhatsApp' }).click()

    await expect(page.getByRole('heading', { name: 'Anúncios', level: 1 })).toBeVisible()
    await expect(page.getByText('Mensagens de novidades para quem pediu para receber.')).toBeVisible()
    await expect(page.getByText('Nenhuma campanha ainda.')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Modelos de mensagem', level: 2 })).toBeVisible()
    await expect(page.getByRole('listitem').filter({ hasText: 'Kits de verão' })).toContainText('Aprovado')
  })

  test('templates → campaign → send: a template goes to review, a campaign counts its audience, `audience_changed` shows the new count, the send runs and "Cancelar envio" leaves the rest', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/anuncios/campanhas')

    // 1. "Novo modelo": the name, the message with "Inserir primeiro nome", a button to the store page.
    await page.getByRole('button', { name: 'Novo modelo' }).first().click()
    const drawer = page.getByRole('dialog', { name: 'Novo modelo' })
    await drawer.getByLabel('Nome do modelo').fill('Ofertas de dezembro')
    await drawer.getByLabel('Mensagem').fill('Oi, ! Tem oferta nova na loja.')
    await drawer.getByLabel('Mensagem').evaluate((area: HTMLTextAreaElement) => area.setSelectionRange(4, 4))
    await drawer.getByRole('button', { name: 'Inserir primeiro nome' }).click()
    await expect(drawer.getByLabel('Mensagem')).toHaveValue('Oi, {{1}}! Tem oferta nova na loja.')
    await drawer.getByLabel('Botão (opcional)').selectOption('page')
    await expect(drawer.getByLabel('Texto do botão')).toHaveValue('Ver na loja')
    const seen = drawer.getByRole('region', { name: 'Como a pessoa vê' })
    await expect(seen).toContainText('Oi, Maria! Tem oferta nova na loja.')
    await expect(seen).toContainText('Para não receber mais, responda Parar.')
    await expect(seen).toContainText('Ver na loja')
    await drawer.getByRole('button', { name: 'Enviar para análise' }).click()

    await expect(page.getByText('Modelo enviado. A Meta vai analisar antes do primeiro envio.')).toBeVisible()
    const row = page.getByRole('listitem').filter({ hasText: 'Ofertas de dezembro' })
    await expect(row).toContainText('Em análise')
    expect(mock.templateCreates).toHaveLength(1)
    expect(mock.templateCreates[0]?.key).toBeTruthy()
    expect(mock.templateCreates[0]?.body).toEqual({ name: 'Ofertas de dezembro', body: 'Oi, {{1}}! Tem oferta nova na loja.', button: { label: 'Ver na loja', target: { kind: 'page' } } })

    // 2. Meta approves it; "Nova campanha" offers it.
    mock.approve()
    await page.reload()
    await expect(page.getByRole('listitem').filter({ hasText: 'Ofertas de dezembro' })).toContainText('Aprovado')
    await page.getByRole('button', { name: 'Nova campanha' }).first().click()
    await expect(page.getByRole('heading', { name: 'Nova campanha', level: 1 })).toBeVisible()
    await page.getByLabel('Nome da campanha').fill('Dezembro')
    await page.getByRole('radio', { name: 'Ofertas de dezembro' }).check()
    await expect(page.getByRole('region', { name: 'Como a pessoa vê' })).toContainText('Oi, Maria! Tem oferta nova na loja.')
    await page.getByRole('radio', { name: 'Todos que aceitaram receber novidades' }).check()

    // 3. The count and the cost are the server's.
    await expect(page.getByText('11 pessoas vão receber.')).toBeVisible()
    await expect(page.getByText('1 ficou de fora porque recebeu uma campanha nos últimos 7 dias.')).toBeVisible()
    await expect(page.getByText(/Custo estimado: R\$\s3,52/)).toBeVisible()
    await expect(page.getByText('As mensagens saem entre 9h e 20h.')).toBeVisible()

    // 4. The audience changes between the count and the send: nothing starts, the new count shows.
    await page.getByRole('button', { name: 'Enviar campanha' }).click()
    const confirm = page.getByRole('dialog', { name: 'Enviar a campanha?' })
    await expect(confirm).toContainText('Enviar para 11 pessoas?')
    mock.people = 10
    await confirm.getByRole('button', { name: 'Enviar', exact: true }).click()
    await expect(page.getByText('O número de pessoas mudou. Confira e envie de novo.')).toBeVisible()
    await expect(page.getByText('10 pessoas vão receber.')).toBeVisible()

    // 5. Sent with the count now on screen.
    await page.getByRole('button', { name: 'Enviar campanha' }).click()
    await expect(page.getByRole('dialog', { name: 'Enviar a campanha?' })).toContainText('Enviar para 10 pessoas?')
    await page.getByRole('dialog', { name: 'Enviar a campanha?' }).getByRole('button', { name: 'Enviar', exact: true }).click()
    await expect(page.getByText('Campanha em envio.')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Dezembro', level: 1 })).toBeVisible()
    await expect(page.getByText('Enviando: 4 de 10.')).toBeVisible()
    await expect(page.getByText('As mensagens saem entre 9h e 20h. Continua às 9h.')).toBeVisible()
    expect(mock.sends.map((one) => one.body.expectedRecipients)).toEqual([11, 10])
    expect(mock.sends.map((one) => one.key).every((key) => key !== null)).toBe(true)
    expect(mock.sends[0]?.key).not.toBe(mock.sends[1]?.key)

    // 6. Counts only: never a person.
    const results = page.getByRole('region', { name: 'Resultados' })
    await expect(results).toContainText('Entregues')
    await expect(results.locator('.counts > div', { hasText: 'Pessoas' })).toContainText('10')
    await expect(results.locator('.counts > div', { hasText: 'Entregues' })).toContainText('3')
    await expect(page.locator('body')).not.toContainText('99123')

    // 7. "Cancelar envio" leaves the rest as "Não enviadas".
    await page.getByRole('button', { name: 'Cancelar envio' }).click()
    await page.getByRole('dialog', { name: 'Cancelar o envio?' }).getByRole('button', { name: 'Cancelar envio' }).click()
    await expect(page.getByText('Envio cancelado.')).toBeVisible()
    expect(mock.cancels).toBe(1)
    await expect(results.locator('.counts > div', { hasText: 'Não enviadas' })).toContainText('6')

    await page.getByRole('navigation', { name: 'Seções de Anúncios' }).getByRole('link', { name: 'Campanhas de WhatsApp' }).click()
    const list = page.getByRole('table', { name: 'Campanhas de WhatsApp' }).getByRole('row')
    await expect(list.nth(1)).toContainText('Dezembro')
    await expect(list.nth(1)).toContainText('Cancelada')
    await expect(list.nth(1)).toContainText('10 pessoas · 3 entregues · 2 lidas')
  })

  test('the Funcionário reads the campaigns and the templates with no buttons', async ({ page }) => {
    await mockCampanhas(page, { role: 'staff' })
    await page.goto('/anuncios/campanhas')

    await expect(page.getByRole('heading', { name: 'Modelos de mensagem', level: 2 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Nova campanha' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Novo modelo' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /Excluir/ })).toHaveCount(0)
  })

  test('"Novidades pelo WhatsApp" in the customer\'s drawer: marks and stops the aceite, asking first, and shows the history', async ({ page }) => {
    const mock = await mockCampanhas(page)
    await page.goto('/clientes')
    await page.getByRole('link', { name: 'Ana Souza' }).click()

    const drawer = page.getByRole('dialog', { name: 'Cliente' })
    const section = drawer.getByRole('region', { name: 'Novidades pelo WhatsApp' })
    await expect(section).toContainText('Recebe novidades pelo WhatsApp desde 01/12/2026.')
    await expect(section).toContainText('Marcou ao fazer o pedido P-0231 na página da loja.')

    await section.getByRole('button', { name: 'Parar de enviar' }).click()
    await expect(section).toContainText('Parar de enviar novidades para Ana? Só volta a receber se pedir de novo.')
    await section.getByRole('group', { name: 'Parar de enviar' }).getByRole('button', { name: 'Parar de enviar' }).click()
    await expect(section).toContainText('Envio de novidades parado.')
    await expect(section).toContainText('Não recebe novidades pelo WhatsApp.')
    expect(mock.newsWrites).toEqual([{ subscribed: false }])

    await section.getByRole('button', { name: 'Marcar que quer receber' }).click()
    await expect(section).toContainText('Marque só se Ana pediu para receber novidades da loja pelo WhatsApp.')
    await section.getByRole('button', { name: 'Marcar', exact: true }).click()
    await expect(section).toContainText('Aceite registrado.')
    expect(mock.newsWrites).toEqual([{ subscribed: false }, { subscribed: true }])

    await section.getByRole('button', { name: 'Ver histórico' }).click()
    await expect(section.getByRole('list', { name: 'Histórico das novidades pelo WhatsApp' }).getByRole('listitem')).toHaveCount(3)
  })
})
