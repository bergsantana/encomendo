import { expect, test } from '@playwright/test'

import { ids, mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized, fillDocument, validCpf } from './support'

// The store page's order flow, against `vite preview` with the API mocked
// (e2e/store-mock.ts), in two projects: `store` at desktop width and
// `store-phone` at 390 x 844 with touch. The real server is covered by the
// real-stack store specs (step 7.20).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the store page, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('Monte o seu, the summary and Finalizar end in Pedido feito, with nothing sideways and 48 px controls', async ({ page }) => {
    const store = await mockStore(page)
    await page.goto('/')

    await expect(page.getByRole('heading', { name: 'Alta RPM' })).toBeVisible()
    await expect(page.getByText('Escolha um kit montado pela loja.')).toBeVisible()
    await expectNoSideScroll(page)

    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await expect(page.getByRole('heading', { name: 'Monte o seu' })).toBeVisible()
    const add = page.getByRole('button', { name: 'Adicionar Espelho retrovisor' })
    await expectThumbSized(48, add, page.getByLabel('Buscar peça'))
    await add.click()
    await page.getByRole('button', { name: 'Aumentar Espelho retrovisor' }).click()

    const bar = page.getByRole('complementary', { name: 'Resumo do pedido' })
    await expect(bar).toContainText('2 peças · R$ 160,00')
    await expectNoSideScroll(page)
    await expectThumbSized(48, bar.getByRole('button', { name: 'Ver pedido' }))
    await bar.getByRole('button', { name: 'Ver pedido' }).click()

    await expect(page.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
    await expect(page.getByText('Pagar agora')).toBeVisible()
    await expect(page.getByText('Sinal (50%)')).toBeVisible()
    await expect(page.getByText('Pronto até sáb., 12/12/2026')).toBeVisible()
    await expectNoSideScroll(page)
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()
    await expect(page.getByText('Informe seu nome.')).toBeVisible()
    await expect(page.getByText('Informe seu WhatsApp.')).toBeVisible()
    await expect(page.getByText('Informe o CPF ou o CNPJ.')).toBeVisible()

    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)
    await page.getByLabel('E-mail').fill('ana@example.com')
    await page.getByLabel('Entrega').check()
    await page.getByLabel('CEP').fill('69000-000')
    await expect(page.getByText('Frete a combinar com a loja').first()).toBeVisible()
    await page.getByLabel('Rua').fill('Rua A')
    await page.getByLabel('Cidade').fill('Manaus')
    await page.getByLabel('UF').selectOption('AM')
    await expectNoSideScroll(page)
    const documentPair = page.getByRole('group', { name: 'CPF ou CNPJ' })
    await expectThumbSized(48, page.getByLabel('Nome', { exact: true }), page.getByLabel('WhatsApp'), documentPair.getByRole('radio', { name: 'CPF', exact: true }), documentPair.getByRole('radio', { name: 'CNPJ', exact: true }), documentPair.getByRole('textbox', { name: 'CPF', exact: true }), page.getByLabel('CEP'), page.getByLabel('Entrega'), page.getByRole('button', { name: 'Fazer pedido e pagar' }))
    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

    await expect(page.getByRole('heading', { name: 'Pedido P-0231: falta pagar' })).toBeVisible()
    await expect(page.getByText('https://altarpm.encomendo.com.br/p/tok_abc123')).toBeVisible()
    await expect(page.getByText('Sinal: R$ 80,00')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Pagar com Pix' })).toBeVisible()
    // Asaas is the only way to pay (ADR 0048): no PIX key, no receipt, no paying later with the store.
    await expect(page.getByText('Chave PIX')).toHaveCount(0)
    await expect(page.getByText('Enviar o comprovante')).toHaveCount(0)
    await expect(page.getByText('Pagar depois')).toHaveCount(0)
    await expect(page.getByText('Enviamos a confirmação para ana@example.com.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Entrar' })).toHaveAttribute('href', '/entrar')
    await expectNoSideScroll(page)

    expect(store.orders).toHaveLength(1)
    const order = store.orders[0]
    expect(order?.key).toBeTruthy()
    expect(order?.body).toMatchObject({
      handover: 'delivery',
      contact: { name: 'Ana Souza', phone: '5592991234567', document: { kind: 'cpf', value: '52998224725' }, email: 'ana@example.com' },
      address: { cep: '69000000', street: 'Rua A', city: 'Manaus', state: 'AM' },
      expected: { totalCents: 16000, readyBy: '2026-12-12', checkout: true },
    })
    expect(order?.body).not.toHaveProperty('website')

    // A reload of the confirmation still shows the link: it was kept for this tab only.
    await page.reload()
    await expect(page.getByText('https://altarpm.encomendo.com.br/p/tok_abc123')).toBeVisible()
    expect(await page.evaluate(() => Object.keys(localStorage).length)).toBe(0)
  })

  test('a store that does not take orders says so under the header and on Finalizar, whose button is off', async ({ page }) => {
    const store = await mockStore(page, { takesOrders: false })
    await page.goto('/')

    const notice = page.getByText('Esta loja ainda não recebe pedidos pelo site.')
    await expect(notice).toBeVisible()
    await expect(page.getByRole('link', { name: 'Falar com a loja' }).first()).toHaveAttribute('href', /^https:\/\/wa\.me\//)
    await expect(page.getByText('Escolha um kit montado pela loja.')).toBeVisible()
    await expectNoSideScroll(page)

    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await expect(page.locator('form').getByText('Esta loja ainda não recebe pedidos pelo site.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Fazer pedido e pagar' })).toBeDisabled()
    await expect(page.getByText('Para confirmar, pague')).toHaveCount(0)
    await expectNoSideScroll(page)
    expect(store.orders).toHaveLength(0)
  })

  test('a 409 store_not_taking_orders turns the button off with the same sentence and saves nothing', async ({ page }) => {
    const store = await mockStore(page, { refuseOrders: true })
    await page.goto('/monte')
    await page.getByRole('button', { name: 'Adicionar Espelho retrovisor' }).click()
    await page.getByRole('button', { name: 'Ver pedido' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()
    await page.getByLabel('Nome', { exact: true }).fill('Ana Souza')
    await page.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await fillDocument(page, validCpf)

    await page.getByRole('button', { name: 'Fazer pedido e pagar' }).click()

    await expect(page.locator('form').getByRole('alert')).toHaveText('Esta loja ainda não recebe pedidos pelo site.')
    await expect(page.getByRole('button', { name: 'Fazer pedido e pagar' })).toBeDisabled()
    await expect(page.getByRole('heading', { name: 'Finalizar' })).toBeVisible()
    await expectNoSideScroll(page)
    expect(store.orders).toHaveLength(1)
  })

  test('a kit: swap an item, choose the option and add it to the order', async ({ page }) => {
    await mockStore(page)
    await page.goto('/?secao=kits')

    await page.getByRole('button', { name: 'Ver kit Kit Banco Touring' }).click()
    await expect(page.getByRole('heading', { name: 'Kit Banco Touring' })).toBeVisible()
    await expect(page.getByText('Separados: R$ 1.000,00')).toBeVisible()
    await expectNoSideScroll(page)

    await page.getByRole('button', { name: 'Adicionar ao pedido' }).click()
    await expect(page.getByText('Escolha Cor da costura.')).toBeVisible()
    await page.getByLabel('Vermelha').check()

    await page.getByRole('button', { name: 'Trocar Banco Touring' }).click()
    const sheet = page.getByRole('dialog', { name: 'Trocar peça' })
    await expect(sheet).toContainText('+ R$ 120,00')
    await expect(sheet).toContainText('Com esta troca o kit perde o desconto e passa a custar R$ 1.020,00.')
    await expectNoSideScroll(page)
    await sheet.getByRole('button', { name: /^Usar esta/ }).click()
    await expect(page.getByText('1× Banco Sport')).toBeVisible()
    await expect(page.getByText(/Kit: R\$\s1\.020,00/)).toBeVisible()

    await page.getByRole('button', { name: 'Adicionar ao pedido' }).click()
    await expect(page.getByText('Kit adicionado ao pedido.')).toBeVisible()
    await page.getByRole('button', { name: 'Ver pedido' }).first().click()
    await expect(page.getByRole('heading', { name: 'Seu pedido' })).toBeVisible()
    await expect(page.getByText('Total')).toBeVisible()
  })

  test('the Serve em step comes first, and its choice stays as a chip', async ({ page }) => {
    const store = await mockStore(page, { filter: true })
    await page.goto('/')

    await expect(page.getByRole('heading', { name: 'Qual a sua moto?' })).toBeVisible()
    await expect(page.getByText('Kits prontos')).toBeHidden()
    expect(store.catalogReads).toHaveLength(0)
    await expectThumbSized(48, page.getByRole('button', { name: 'CG 160' }), page.getByRole('button', { name: 'Ver tudo' }))

    await page.getByRole('button', { name: 'CG 160' }).click()
    await expect(page.getByRole('button', { name: 'Remover filtro CG 160' })).toBeVisible()
    await expect(page.getByText('Mostramos só o que serve para CG 160.')).toBeVisible()
    await expect(page.getByText('Kits prontos').first()).toBeVisible()
    expect(store.catalogReads).toEqual([ids.cg])

    await page.getByRole('link', { name: /Monte o seu/ }).click()
    await expect(page.getByRole('button', { name: 'Remover filtro CG 160' })).toHaveCount(0)
    await page.goBack()
    await expect(page.getByRole('button', { name: 'Remover filtro CG 160' })).toBeVisible()
  })

  test('a store in preparation, and an address that names no store', async ({ page }) => {
    await mockStore(page, { published: false })
    await page.goto('/')
    await expect(page.getByText('Loja em preparação. Volte em breve.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Falar com a loja' })).toBeVisible()
    await expectNoSideScroll(page)

    await page.unrouteAll()
    await mockStore(page, { notFound: true })
    await page.goto('/')
    await expect(page.getByText('Loja não encontrada.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Ir para Minhas encomendas' })).toBeVisible()
  })

  test('the tracking box opens /p/{token}', async ({ page }) => {
    await mockStore(page)
    await page.goto('/')

    await page.getByLabel('Tem o link do pedido? Cole aqui.').fill('https://altarpm.localhost:4174/p/tok_abc123')
    await page.getByRole('button', { name: 'Abrir' }).click()

    await expect(page).toHaveURL(/\/p\/tok_abc123$/)
  })
})
