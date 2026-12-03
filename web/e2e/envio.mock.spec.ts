import { expect, test } from '@playwright/test'

import { authorizeUrl, localRule, mockEnvio } from './envio-mock'

// Configurações › Envio and "Peso e medidas" of Catálogo at desktop size, against
// `vite preview` with the API mocked (e2e/envio-mock.ts, written from
// docs/api/openapi.yaml), so this spec runs in CI with no stack. The phone sizes
// are in phone-envio.mock.spec.ts and the real server in milestone 11's stack
// flow (step 11.14).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Envio with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the Dono connects Melhor Envio: the button sends the browser to the authorization page', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/configuracoes')

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByRole('heading', { name: 'Envio', level: 2 })).toBeVisible()
    await expect(envio.getByText('Calcule o frete dos Correios e de outras transportadoras')).toBeVisible()
    await envio.getByRole('button', { name: 'Conectar Melhor Envio' }).click()

    await expect(page).toHaveURL(authorizeUrl)
    expect(mock.connects).toBe(1)
  })

  test('back from Melhor Envio the section says "Melhor Envio conectado." once, shows the account and drops the query', async ({ page }) => {
    const mock = await mockEnvio(page)
    mock.state.connection = 'connected'
    await page.goto('/configuracoes?melhorEnvio=conectado#envio')

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByRole('status').filter({ hasText: 'Melhor Envio conectado.' })).toBeVisible()
    await expect(envio.getByText('Conectado à conta ana@altarpm.com.br')).toBeVisible()
    await expect(envio.getByText('Saldo no Melhor Envio: R$ 125,50')).toBeVisible()
    await expect(page).toHaveURL(/\/configuracoes#envio$/)

    await page.reload()
    await expect(envio.getByText('Conectado à conta ana@altarpm.com.br')).toBeVisible()
    await expect(envio.getByText('Melhor Envio conectado.')).toBeHidden()
  })

  test('a connection to renew asks to reconnect, and "Desconectar" asks first', async ({ page }) => {
    const mock = await mockEnvio(page, { connection: 'needs_reconnect' })
    await page.goto('/configuracoes')

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Reconecte o Melhor Envio para calcular fretes.')).toBeVisible()
    await expect(envio.getByRole('button', { name: 'Reconectar Melhor Envio' })).toBeVisible()

    await envio.getByRole('button', { name: 'Desconectar' }).click()
    const dialog = page.getByRole('dialog', { name: 'Desconectar o Melhor Envio?' })
    await expect(dialog).toContainText('As etiquetas já compradas continuam valendo no Melhor Envio.')
    await dialog.getByRole('button', { name: 'Desconectar' }).click()

    await expect(envio.getByText('Melhor Envio desconectado.')).toBeVisible()
    await expect(envio.getByRole('button', { name: 'Conectar Melhor Envio' })).toBeVisible()
    expect(mock.disconnects).toBe(1)
  })

  test('with the server switch off there is no button, only the Tabela de frete', async ({ page }) => {
    await mockEnvio(page, { melhorEnvioEnabled: false })
    await page.goto('/configuracoes')

    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('O cálculo por transportadora ainda não está disponível. Use a Tabela de frete.')).toBeVisible()
    await expect(envio.getByRole('button', { name: /Melhor Envio/ })).toHaveCount(0)
    await expect(envio.getByRole('button', { name: 'Adicionar regra' })).toBeVisible()
  })

  test('"Endereço de envio" saves the sender as digits, with "Declarar o valor dos produtos"', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })

    await expect(envio.getByLabel('Declarar o valor dos produtos')).toBeChecked()
    await envio.getByLabel('Nome de quem envia').fill('Alta RPM Acessórios')
    await envio.getByLabel('CPF ou CNPJ').fill('529.982.247-25')
    await envio.getByLabel('Telefone').fill('(92) 99123-4567')
    await envio.getByLabel('E-mail').fill('envio@altarpm.com.br')
    await envio.getByLabel('CEP', { exact: true }).fill('69050-000')
    await envio.getByLabel('Rua').fill('Avenida Djalma Batista')
    await envio.getByLabel('Número').fill('1000')
    await envio.getByLabel('Bairro').fill('Chapada')
    await envio.getByLabel('Cidade').fill('Manaus')
    await envio.getByLabel('UF', { exact: true }).selectOption('AM')
    await envio.getByRole('button', { name: 'Salvar', exact: true }).click()

    await expect(envio.getByText('Endereço de envio salvo.')).toBeVisible()
    expect(mock.settings).toEqual([{ origin: expect.objectContaining({ document: '52998224725', phone: '92991234567', postalCode: '69050000', state: 'AM' }), declareValue: true, version: 1 }])
  })

  test('"Tabela de frete": a rule by UF and one by CEP range, saved in order', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })
    await expect(envio.getByText('Nenhuma regra ainda.')).toBeVisible()

    // A rule's group is named by its own name, which changes as it is typed: rows are found by position.
    const rules = envio.locator('fieldset')
    await envio.getByRole('button', { name: 'Adicionar regra' }).click()
    const first = rules.nth(0)
    await first.getByLabel('Nome da regra').fill('Sudeste')
    await first.getByLabel('Região').selectOption('states')
    await first.getByLabel('SP', { exact: true }).check()
    await first.getByLabel('RJ', { exact: true }).check()
    await first.getByLabel('Frete', { exact: true }).fill('35,00')
    await first.getByLabel('Prazo (dias úteis)').fill('5')

    await envio.getByRole('button', { name: 'Adicionar regra' }).click()
    const second = rules.nth(1)
    await second.getByLabel('Nome da regra').fill('Entrega local')
    await second.getByLabel('Região').selectOption('cep_ranges')
    await second.getByRole('button', { name: 'Adicionar faixa' }).click()
    await second.getByLabel('De', { exact: true }).fill('69000-000')
    await second.getByLabel('Até', { exact: true }).fill('69099-999')
    await second.getByLabel('Frete', { exact: true }).fill('15')
    await second.getByLabel('Prazo (dias úteis)').fill('1')
    await second.getByLabel('Grátis acima de').fill('300')
    await second.getByRole('button', { name: 'Subir' }).click()
    await envio.getByRole('button', { name: 'Salvar tabela' }).click()

    await expect(envio.getByText('Tabela de frete salva.')).toBeVisible()
    expect(mock.rules).toEqual([
      {
        rules: [
          { label: 'Entrega local', region: 'cep_ranges', cepRanges: [{ from: '69000000', to: '69099999' }], priceCents: 1500, days: 1, freeAboveCents: 30000 },
          { label: 'Sudeste', region: 'states', states: ['RJ', 'SP'], priceCents: 3500, days: 5 },
        ],
        version: 1,
      },
    ])
  })

  test('a saved rule opens with its fields and a wrong range is named before the call', async ({ page }) => {
    const mock = await mockEnvio(page, { rules: [localRule] })
    await page.goto('/configuracoes')
    const envio = page.getByRole('region', { name: 'Envio' })
    const rule = envio.getByRole('group', { name: 'Entrega local' })

    await expect(rule.getByLabel('Frete', { exact: true })).toHaveValue('15,00')
    await expect(rule.getByLabel('Grátis acima de')).toHaveValue('300,00')
    await rule.getByLabel('De', { exact: true }).fill('69100000')
    await envio.getByRole('button', { name: 'Salvar tabela' }).click()

    await expect(rule.getByText('O CEP inicial vem antes do final.')).toBeVisible()
    expect(mock.rules).toHaveLength(0)
  })

  test('"Peso e medidas" on an item: all four or none, saved as numbers, and cleared with null', async ({ page }) => {
    const mock = await mockEnvio(page)
    await page.goto('/catalogo')
    await page.getByRole('button', { name: 'Banco de couro Scrambler' }).click()
    const drawer = page.getByRole('dialog', { name: 'Editar item' })
    const box = drawer.getByRole('group', { name: 'Peso e medidas' })

    await expect(box).toContainText('Com a embalagem. Sem peso e medidas, o item não entra no cálculo por transportadora.')
    await box.getByLabel('Peso (g)').fill('1200')
    await drawer.getByRole('button', { name: 'Salvar' }).click()
    await expect(box).toContainText('Preencha peso, altura, largura e comprimento, ou deixe todos em branco.')
    expect(mock.items).toHaveLength(0)

    await box.getByLabel('Altura (cm)').fill('20')
    await box.getByLabel('Largura (cm)').fill('30')
    await box.getByLabel('Comprimento (cm)').fill('40')
    await drawer.getByRole('button', { name: 'Salvar' }).click()
    await expect(drawer).toBeHidden()
    expect(mock.items.at(-1)?.package).toEqual({ weightGrams: 1200, heightCm: 20, widthCm: 30, lengthCm: 40 })

    await page.getByRole('button', { name: 'Banco de couro Scrambler' }).click()
    const again = page.getByRole('dialog', { name: 'Editar item' }).getByRole('group', { name: 'Peso e medidas' })
    await expect(again.getByLabel('Peso (g)')).toHaveValue('1200')
    for (const label of ['Peso (g)', 'Altura (cm)', 'Largura (cm)', 'Comprimento (cm)']) await again.getByLabel(label).fill('')
    await page.getByRole('dialog', { name: 'Editar item' }).getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByRole('dialog', { name: 'Editar item' })).toBeHidden()
    expect(mock.items.at(-1)?.package).toBeNull()
  })
})
