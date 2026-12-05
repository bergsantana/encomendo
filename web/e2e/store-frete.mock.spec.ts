import { expect, test, type Page } from '@playwright/test'

import { mockFrete, posted } from './store-frete-mock'
import { ids, mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized, fillDocument, validCpf } from './support'

// "Calcular frete", the frete at Finalizar and Envio on Acompanhar pedido (milestone 11,
// ADR 0038), against `vite preview` with the API mocked (e2e/store-frete-mock.ts), in two
// projects: `store` at desktop width and `store-phone` at 390 x 844 with touch (the config
// runs every `store-*.mock.spec.ts` at both sizes). The real server is covered by
// m11-store-flow.ts. The "internal data" check at the end reads every answer the page got.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

/** internal is what no store answer may hold: a label's cost, Melhor Envio's ids, a supplier or the store's document. */
const internal = /labelCost|melhorEnvio|melhor_envio|supplier|fornecedor|originDocument|"cost"|margin/i

/** watchAnswers keeps every body of /api/v1/store/* and /api/v1/me/* the page received. */
function watchAnswers(page: Page): string[] {
  const bodies: string[] = []
  page.on('response', (response) => {
    if (!/\/api\/v1\/(store|me)\//.test(response.url())) return
    void response.text().then((text) => bodies.push(text), () => undefined)
  })
  return bodies
}

test.describe('Calcular frete and Envio, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own flow')

  test('an item detail and a kit detail calculate the frete by CEP, with nothing sideways', async ({ page }) => {
    await mockStore(page)
    const frete = await mockFrete(page)
    await page.goto('/monte')

    await page.getByRole('button', { name: 'Espelho retrovisor', exact: true }).click()
    const detail = page.getByRole('dialog', { name: 'Espelho retrovisor' })
    await expect(detail.getByRole('heading', { name: 'Calcular frete' })).toBeVisible()
    await expect(detail.getByText('Só números, como 69050000.')).toBeVisible()
    await expect(detail.getByRole('link', { name: 'Não sei meu CEP' })).toHaveAttribute('target', '_blank')
    await expectThumbSized(48, detail.getByLabel('CEP'), detail.getByRole('button', { name: 'Calcular' }))

    await detail.getByLabel('CEP').fill('6905')
    await detail.getByRole('button', { name: 'Calcular' }).click()
    await expect(detail.getByText('Confira o CEP: use 8 dígitos.')).toBeVisible()
    expect(frete.shippingQuotes).toHaveLength(0)

    await detail.getByLabel('CEP').fill('69050-000')
    await detail.getByRole('button', { name: 'Calcular' }).click()
    await expect(detail.getByText('Entrega local')).toBeVisible()
    await expect(detail.getByText('R$ 15,00')).toBeVisible()
    await expect(detail.getByText('Chega em até 1 dia útil depois de enviado')).toBeVisible()
    await expect(detail.getByText('Correios SEDEX')).toBeVisible()
    await expect(detail.getByText('Chega em até 2 dias úteis depois de enviado')).toBeVisible()
    await expect(detail.getByText('O prazo da transportadora começa quando o pedido sai da loja.')).toBeVisible()
    await expectNoSideScroll(page)
    expect(frete.shippingQuotes[0]).toEqual({ lines: [{ itemId: ids.mirror, quantity: 1 }], cep: '69050000' })

    await page.goto(`/kits/${ids.kit}`)
    await expect(page.getByText('Escolha Cor da costura para calcular o frete.')).toBeVisible()
    await page.getByLabel('Vermelha').check()
    await page.getByLabel('CEP').fill('69050-000')
    await page.getByRole('button', { name: 'Calcular' }).click()
    await expect(page.getByText('Correios SEDEX')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('Finalizar asks the CEP, requires an option, shows the frete outside the sinal and places the order with the option id', async ({ page }) => {
    await mockStore(page)
    const frete = await mockFrete(page)
    const answers = watchAnswers(page)
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)
    await page.getByLabel('Entrega').check()
    await page.getByLabel('CEP').fill('69050-000')
    await page.getByLabel('Rua').fill('Rua A')
    await page.getByLabel('Cidade').fill('Manaus')
    await page.getByLabel('UF').selectOption('AM')

    const entrega = page.getByRole('radio', { name: /Entrega local/ })
    await expect(entrega).toBeVisible()
    await expectThumbSized(48, entrega, page.getByRole('radio', { name: /Correios SEDEX/ }))
    await expectNoSideScroll(page)
    // Nothing is sent without a choice, and the page never asks for the CPF of whoever receives: the label takes the order's document.
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
    await expect(page.getByText('Escolha uma opção de frete.')).toBeVisible()
    expect(frete.orders).toHaveLength(0)
    await expect(page.getByText('CPF de quem')).toHaveCount(0)

    await page.getByRole('radio', { name: /Correios SEDEX/ }).check()
    await expect(page.getByText('Frete (Correios SEDEX): R$ 35,90')).toBeVisible()
    await expect(page.getByText('O frete não entra no sinal.')).toBeVisible()
    await expect(page.getByText('Pagar agora')).toBeVisible()
    await expect(page.getByText(/Total\s*R\$\s115,90/)).toBeVisible()
    await expectNoSideScroll(page)

    // A new CEP drops the choice and asks again.
    await page.getByLabel('CEP').fill('01310-100')
    await expect(page.getByText('O CEP mudou. Escolha o frete de novo.')).toBeVisible()
    await page.getByLabel('CEP').fill('69050-000')
    await page.getByRole('radio', { name: /Correios SEDEX/ }).check()
    await expect(page.getByText('Frete (Correios SEDEX): R$ 35,90')).toBeVisible()

    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
    await expect(page.getByText('Frete R$ 35,90 (Correios SEDEX), chega em até 2 dias úteis depois de enviado')).toBeVisible()
    await expect(page.getByText('R$ 40,00').first()).toBeVisible()
    await expectNoSideScroll(page)

    expect(frete.orders).toHaveLength(1)
    expect(frete.orders[0]).toMatchObject({ handover: 'delivery', shippingOptionId: 'me-1', address: { cep: '69050000' }, expected: { totalCents: 11590 } })
    expect(JSON.stringify(frete.orders[0])).not.toMatch(/freight|"price"/)
    expect(answers.join('\n')).not.toMatch(internal)
  })

  test('a store with no option at all says "Frete a combinar com a loja" and sends no option', async ({ page }) => {
    await mockStore(page)
    const frete = await mockFrete(page, { offered: [] })
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('complementary', { name: 'Resumo do pedido' }).getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)
    await page.getByLabel('Entrega').check()
    await page.getByLabel('CEP').fill('69050-000')
    await page.getByLabel('Rua').fill('Rua A')
    await page.getByLabel('Cidade').fill('Manaus')
    await page.getByLabel('UF').selectOption('AM')

    await expect(page.getByText('Frete a combinar com a loja').first()).toBeVisible()
    await expect(page.getByText('A loja combina o frete com você pelo WhatsApp.')).toBeVisible()
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

    await expect(page.getByText('Frete a combinar com a loja')).toBeVisible()
    expect(frete.orders[0]).not.toHaveProperty('shippingOptionId')
    await expectNoSideScroll(page)
  })

  test('carriers that failed leave the store\'s own options, with the sentence of the design', async ({ page }) => {
    await mockStore(page)
    await mockFrete(page, { offered: ['local'], carrierFailed: true })
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Espelho retrovisor', exact: true }).click()
    const detail = page.getByRole('dialog', { name: 'Espelho retrovisor' })

    await detail.getByLabel('CEP').fill('69050000')
    await detail.getByRole('button', { name: 'Calcular' }).click()

    await expect(detail.getByText('Não foi possível calcular o frete por transportadora agora.')).toBeVisible()
    await expect(detail.getByText('Entrega local')).toBeVisible()
    await expectNoSideScroll(page)
  })

  for (const style of [
    { name: 'Padrão', key: undefined },
    { name: 'Custom', key: 'motos_cruiser_1' },
    { name: 'Clássica', key: 'motos_cruiser_2' },
    { name: 'Esportiva', key: 'motos_sport' },
  ]) {
    test(`Acompanhar pedido shows Envio in the ${style.name} style, with 48 px controls and nothing sideways`, async ({ page }) => {
      await mockStore(page, { colour: 'vinho', ...(style.key === undefined ? {} : { presentationKey: style.key }) })
      await mockFrete(page, { shipments: [posted] })
      const answers = watchAnswers(page)
      await page.goto('/p/tok_abc123')

      await expect(page.getByRole('heading', { name: 'Pedido P-0231' })).toBeVisible()
      await expect(page.getByRole('heading', { name: 'Envio' })).toBeVisible()
      await expect(page.getByText('Transportadora: Correios SEDEX')).toBeVisible()
      await expect(page.getByText('Código de rastreio: AA123456789BR')).toBeVisible()
      await expect(page.getByText(/Postado em .*05\/12\/2026 às \d{2}:\d{2}/)).toBeVisible()
      await expect(page.getByText(/Saiu para entrega em/)).toBeVisible()
      await expect(page.getByText('Frete R$ 15,00 (Entrega local)')).toBeVisible()
      await expect(page.getByRole('link', { name: 'Abrir site da transportadora' })).toHaveAttribute('href', 'https://rastreamento.correios.com.br/app/index.php')
      await expect(page.getByRole('link', { name: 'Abrir site da transportadora' })).toHaveAttribute('rel', /noopener/)
      await expectThumbSized(48, page.getByRole('button', { name: 'Copiar código' }), page.getByRole('link', { name: 'Abrir site da transportadora' }))
      await expectNoSideScroll(page)
      if (style.key !== undefined) await expect(page.locator('.enc-store')).toHaveAttribute('data-presentation', style.key)

      await page.getByRole('button', { name: 'Copiar código' }).click()
      await expect(page.getByText(/Código copiado\.|Não foi possível copiar\. Selecione o código e copie\./)).toBeVisible()
      expect(answers.join('\n')).not.toMatch(internal)
    })
  }

  test('an order in transit shows the store\'s Enviado step as the current one, with its shipment, and nothing sideways', async ({ page }) => {
    await mockStore(page)
    await mockFrete(page, { shipments: [posted], inTransit: true })
    const answers = watchAnswers(page)
    await page.goto('/p/tok_abc123')

    const current = page.locator('[aria-current="step"]')
    await expect(current).toContainText('Enviado')
    await expect(current).toContainText('Agora')
    await expect(page.locator('ol li')).toHaveCount(4)
    await expect(page.getByText('Código de rastreio: AA123456789BR')).toBeVisible()
    await expectNoSideScroll(page)
    expect(answers.join('\n')).not.toMatch(internal)
  })

  test('a label prepared and not yet posted says so, with no code', async ({ page }) => {
    await mockStore(page)
    await mockFrete(page, { shipments: [{ carrier: 'correios', carrierName: 'Correios', serviceName: 'SEDEX', state: 'prepared', events: [] }] })
    await page.goto('/p/tok_abc123')

    await expect(page.getByText('A loja já preparou o envio. O código de rastreio aparece aqui quando o pacote for postado.')).toBeVisible()
    await expect(page.getByText('Código de rastreio:')).toHaveCount(0)
    await expectNoSideScroll(page)
  })
})
