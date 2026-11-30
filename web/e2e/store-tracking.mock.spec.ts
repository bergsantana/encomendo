import { expect, test } from '@playwright/test'

import { goodCode, mockClient } from './store-client-mock'
import { mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// Acompanhar pedido (/p/{token}) and "Adicionar às minhas encomendas", against
// `vite preview` with the API mocked (e2e/store-mock.ts and
// e2e/store-client-mock.ts), at desktop width and at 390 x 844. The real server
// is covered by the real-stack store specs (step 7.20).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('tracking an order, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('shows the order by its link with nothing sideways, and sends no referrer', async ({ page }) => {
    await mockStore(page)
    await mockClient(page)
    await page.goto('/p/tok_abc123')

    await expect(page.getByRole('heading', { name: 'Pedido P-0231' })).toBeVisible()
    await expect(page.getByText('Entrega prevista: sáb., 12/12/2026')).toBeVisible()
    await expect(page.getByText('Retirada na loja: Rua das Flores, 10')).toBeVisible()
    await expect(page.locator('[aria-current="step"]')).toContainText('Em produção')
    await expect(page.locator('[aria-current="step"]')).toContainText('Agora')
    await expect(page.getByText('2× Espelho retrovisor')).toBeVisible()
    await expect(page.getByText('A caminho')).toBeVisible()
    await expect(page.getByText('Falta')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Falar com a loja' }).last()).toHaveAttribute('href', /^https:\/\/wa\.me\//)
    await expect(page.locator('meta[name="referrer"]')).toHaveAttribute('content', 'no-referrer')
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Adicionar às minhas encomendas' }), page.getByRole('link', { name: 'Falar com a loja' }).last())

    await page.goto('/')
    await expect(page.locator('meta[name="referrer"]')).toHaveCount(0)
  })

  test('words an unknown link by where it came from', async ({ page }) => {
    await mockStore(page)
    await mockClient(page)

    await page.goto('/p/tok_old')
    await expect(page.getByText('Este link não vale mais. Peça o link novo à loja.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Falar com a loja' }).last()).toBeVisible()
    await expectNoSideScroll(page)

    await page.goto('/')
    await page.getByLabel('Tem o link do pedido? Cole aqui.').fill('https://altarpm.localhost:4174/p/tok_unknown')
    await page.getByRole('button', { name: 'Abrir' }).click()
    await expect(page.getByText('Não achamos este pedido. Confira o link que a loja enviou.')).toBeVisible()
  })

  test('an anonymous client signs in with a code and the order is added at once', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page)
    await page.goto('/p/tok_abc123')

    await page.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
    await expect(page).toHaveURL(/\/entrar$/)
    await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
    await expectNoSideScroll(page)

    await page.getByLabel('E-mail').fill('ana@example.com')
    await page.getByRole('button', { name: 'Receber código' }).click()
    await expect(page.getByText('Enviamos um código de 6 dígitos para ana@example.com. Ele vale por 10 minutos.')).toBeVisible()
    await expectThumbSized(48, page.getByLabel('Código'), page.getByRole('button', { name: 'Entrar' }), page.getByRole('button', { name: 'Usar outro e-mail' }))

    await page.getByLabel('Código').fill('000000')
    await page.getByRole('button', { name: 'Entrar' }).click()
    await expect(page.getByText('Código incorreto. Você tem mais 4 tentativas.')).toBeVisible()

    await page.getByLabel('Código').fill(goodCode)
    await page.getByRole('button', { name: 'Entrar' }).click()

    await expect(page).toHaveURL(/\/p\/tok_abc123$/)
    await expect(page.getByText('Pedido adicionado às suas encomendas.')).toBeVisible()
    expect(client.claims).toEqual(['tok_abc123'])
    expect(client.codesAsked).toEqual(['ana@example.com'])
    expect(await page.evaluate(() => Object.keys(localStorage).length)).toBe(0)
    await expectNoSideScroll(page)
  })

  test('Google keeps the order to add through the trip to conta, and no URL on the way holds the token', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page)
    const visited: string[] = []
    page.on('framenavigated', (frame) => visited.push(frame.url()))
    await page.goto('/p/tok_abc123')

    await page.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
    await expect(page).toHaveURL(/\/entrar$/)
    const href = (await page.getByRole('link', { name: 'Continuar com o Google' }).getAttribute('href')) ?? ''
    expect(decodeURIComponent(href)).not.toContain('/p/')
    await page.goto(href)
    await page.getByRole('button', { name: 'Continuar com o Google' }).click()

    await expect(page).toHaveURL(/\/p\/tok_abc123$/)
    await expect(page.getByText('Pedido adicionado às suas encomendas.')).toBeVisible()
    expect(client.claims).toEqual(['tok_abc123'])
    expect(visited.filter((url) => url.includes('/p/') && !/^http:\/\/altarpm\.localhost:4174\/p\/tok_abc123$/.test(url))).toEqual([])
    expect(visited.filter((url) => url.includes('conta.localhost')).every((url) => !url.includes('tok_'))).toBe(true)
  })

  test('a signed-in client adds the order with one tap, and hears when it is in another account', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page, { signedIn: true })
    await page.goto('/p/tok_abc123')

    await page.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
    await expect(page.getByText('Pedido adicionado às suas encomendas.')).toBeVisible()
    expect(client.claims).toEqual(['tok_abc123'])

    await page.unrouteAll()
    await mockStore(page)
    await mockClient(page, { signedIn: true, claim: 'claimed_by_other' })
    await page.goto('/p/tok_abc123')
    await page.getByRole('button', { name: 'Adicionar às minhas encomendas' }).click()
    await expect(page.getByText('Este pedido já está em outra conta. Se foi engano, fale com a loja.')).toBeVisible()
  })

  test('after the sinal is recorded the page shows the order at its next step, not "Aguardando o sinal"', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page)
    await page.goto('/p/tok_sinal')

    await expect(page.getByRole('heading', { name: 'Pedido P-0300' })).toBeVisible()
    await expect(page.getByText(/Aguardando o sinal\./)).toBeVisible()
    await expect(page.locator('[aria-current="step"]')).toContainText('Aguardando pagamento')

    // The store records the sinal: the server moves the order, and the client's next look shows it.
    client.sinalRecorded = true
    await page.reload()

    await expect(page.getByRole('heading', { name: 'Pedido P-0300' })).toBeVisible()
    await expect(page.locator('[aria-current="step"]')).toContainText('Pedido confirmado')
    await expect(page.getByText(/Aguardando o sinal\./)).toBeHidden()
    await expect(page.getByText('Entrega prevista: sáb., 12/12/2026')).toBeVisible()
    await expectNoSideScroll(page)
  })
})
