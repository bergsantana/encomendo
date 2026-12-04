import { expect, test } from '@playwright/test'

import { localRule, mockEnvio, rulesOf } from './envio-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Configurações › Envio and "Peso e medidas" of Catálogo at phone size (ADR
// 0029), in the `phone` project of playwright.config.ts: 390 x 844, touch. Like
// envio.mock.spec.ts it runs against `vite preview` with the API mocked
// (e2e/envio-mock.ts). Nothing may scroll sideways, every control a thumb hits
// is 48 px tall, each rule is a card, and the sheet's "Salvar" stays in reach.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Envio at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the drawer leads to Configurações, and Envio fits the screen with its buttons a thumb can hit', async ({ page }) => {
    await mockEnvio(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Configurações', exact: true }).click()

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByRole('heading', { name: 'Envio', level: 2 })).toBeVisible()
    await envio.getByRole('button', { name: 'Conectar Melhor Envio' }).scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, envio.getByRole('button', { name: 'Conectar Melhor Envio' }), envio.getByLabel('Nome de quem envia'), envio.getByLabel('UF', { exact: true }), envio.getByLabel('Declarar o valor dos produtos'), envio.getByRole('button', { name: 'Salvar', exact: true }))
  })

  test('"Remuneração por postagem": its two fields are one under the other, a thumb can hit them, and nothing scrolls sideways', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })
    const fee = envio.getByRole('group', { name: 'Remuneração por postagem' })

    const percent = fee.getByLabel('Porcentagem sobre o frete')
    const fixed = fee.getByLabel('Valor fixo por envio')
    await percent.scrollIntoViewIfNeeded()
    await expectNoSideScroll(page)
    await expectThumbSized(48, percent, fixed)
    const [percentBox, fixedBox] = [await percent.boundingBox(), await fixed.boundingBox()]
    expect(fixedBox?.y ?? 0).toBeGreaterThan((percentBox?.y ?? 0) + (percentBox?.height ?? 0))

    await percent.fill('10')
    await fixed.fill('2')
    const save = envio.getByRole('button', { name: 'Salvar remuneração' })
    await expectThumbSized(48, save)
    await save.click()
    await expect(envio.getByText('Remuneração por postagem salva.')).toBeVisible()
    expect(mock.postingFees).toEqual([{ postingFee: { basisPoints: 1000, fixedCents: 200 }, version: 1 }])
  })

  test('the Admin reaches Configurações through the drawer and its fee form fits the screen', async ({ page }) => {
    const mock = await mockEnvio(page, { role: 'admin' })
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Configurações', exact: true }).click()

    const envio = page.getByRole('region', { name: 'Envio' })
    const fee = envio.getByRole('group', { name: 'Remuneração por postagem' })
    await expect(fee.getByLabel('Porcentagem sobre o frete')).toBeVisible()
    await expect(envio.getByLabel('Nome de quem envia')).toHaveCount(0)
    await expectNoSideScroll(page)
    await expectThumbSized(48, fee.getByLabel('Porcentagem sobre o frete'), fee.getByLabel('Valor fixo por envio'), envio.getByRole('button', { name: 'Salvar remuneração' }))

    await fee.getByLabel('Porcentagem sobre o frete').fill('7,5')
    await envio.getByRole('button', { name: 'Salvar remuneração' }).click()
    await expect(envio.getByText('Remuneração por postagem salva.')).toBeVisible()
    expect(mock.postingFees).toEqual([{ postingFee: { basisPoints: 750, fixedCents: 0 }, version: 1 }])
  })

  test('connected: the account, the balance and the three actions stay inside the screen', async ({ page }) => {
    const mock = await mockEnvio(page)
    mock.state.connection = 'connected'
    await page.goto('/configuracoes')

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Conectado à conta ana@altarpm.com.br')).toBeVisible()
    await expect(envio.getByText('Saldo no Melhor Envio: R$ 125,50')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, envio.getByRole('button', { name: 'Reconectar' }), envio.getByRole('button', { name: 'Desconectar' }), envio.getByRole('link', { name: 'Abrir o Melhor Envio' }))

    await envio.getByRole('button', { name: 'Desconectar' }).click()
    await expectSheetFits(page, 'Desconectar o Melhor Envio?', ['Desconectar', 'Voltar'])
  })

  test('each rule is a card: the UFs are four to a row, and nothing scrolls sideways', async ({ page }) => {
    await mockEnvio(page, { rules: [localRule] })
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })

    await envio.getByRole('button', { name: 'Adicionar regra' }).click()
    const rule = rulesOf(envio).nth(1)
    await rule.getByLabel('Região').selectOption('states')
    await expect(rule.getByLabel('AC', { exact: true })).toBeVisible()
    await rule.getByLabel('SP', { exact: true }).check()
    await expectNoSideScroll(page)
    await expectThumbSized(48, rule.getByLabel('Nome da regra'), rule.getByLabel('Região'), rule.getByLabel('SP', { exact: true }), rule.getByLabel('Frete', { exact: true }), rule.getByLabel('Prazo (dias úteis)'), rule.getByLabel('Grátis acima de'), rule.getByRole('button', { name: 'Remover regra' }))

    const first = envio.getByRole('group', { name: 'Entrega local' })
    await first.getByRole('button', { name: 'Adicionar faixa' }).scrollIntoViewIfNeeded()
    await first.getByRole('button', { name: 'Adicionar faixa' }).click()
    await expect(first.getByRole('group', { name: 'Faixa de CEP 2' })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('"Salvar tabela" stays in reach while the cards scroll, above the bottom bar', async ({ page }) => {
    await mockEnvio(page, { rules: [localRule] })
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })
    for (let rule = 0; rule < 3; rule += 1) await envio.getByRole('button', { name: 'Adicionar regra' }).click()

    const save = envio.getByRole('button', { name: 'Salvar tabela' })
    await envio.getByRole('group', { name: 'Entrega local' }).scrollIntoViewIfNeeded()
    await expect(save).toBeInViewport({ ratio: 1 })
    const bar = page.getByRole('navigation', { name: 'Navegação principal' })
    if (await bar.isVisible()) {
      const [saveBox, barBox] = [await save.boundingBox(), await bar.boundingBox()]
      expect((saveBox?.y ?? 0) + (saveBox?.height ?? 0)).toBeLessThanOrEqual(barBox?.y ?? 0)
    }
  })

  test('"Peso e medidas" in the item sheet: the fields fit, and "Salvar" is in the sticky footer', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/catalogo')
    await page.getByRole('button', { name: 'Banco de couro Scrambler' }).first().click()

    const sheet = await expectSheetFits(page, 'Editar item', ['Salvar', 'Cancelar'])
    const box = sheet.getByRole('group', { name: 'Peso e medidas' })
    await box.scrollIntoViewIfNeeded()
    await expectThumbSized(48, box.getByLabel('Peso (g)'), box.getByLabel('Altura (cm)'), box.getByLabel('Largura (cm)'), box.getByLabel('Comprimento (cm)'))
    await box.getByLabel('Peso (g)').fill('1200')
    await box.getByLabel('Altura (cm)').fill('20')
    await box.getByLabel('Largura (cm)').fill('30')
    await box.getByLabel('Comprimento (cm)').fill('40')
    await expectNoSideScroll(page)
    await sheet.getByRole('button', { name: 'Salvar' }).click()

    await expect(sheet).toBeHidden()
    expect(mock.items.at(-1)?.package).toEqual({ weightGrams: 1200, heightCm: 20, widthCm: 30, lengthCm: 40 })
  })
})
