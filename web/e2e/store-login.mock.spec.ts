import { expect, test } from '@playwright/test'

import { goodCode, mockClient } from './store-client-mock'
import { mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// Entrar (e-mail code and Google through the conta host) and Minhas encomendas,
// against `vite preview` with the API mocked, at desktop width and at 390 x 844.
// The preview is built with a Google client id, so the Google link shows; the
// Identity Services script is played by e2e/store-client-mock.ts. The real
// server is covered by the real-stack store specs (step 7.20).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''
const conta = 'http://conta.localhost:4174'

test.describe('client sign-in and Minhas encomendas, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('signs in with a code, lists the orders by store, opens one, renames, and leaves', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page)
    await page.goto('/minhas-encomendas')

    // Not signed in: Entrar, and back here after it.
    await expect(page).toHaveURL(/\/entrar\?volta=\/minhas-encomendas$/)
    await page.getByRole('button', { name: 'Receber código' }).click()
    await expect(page.getByText('Informe seu e-mail.')).toBeVisible()
    await page.getByLabel('E-mail').fill('ana@exemplo')
    await page.getByRole('button', { name: 'Receber código' }).click()
    await expect(page.getByText('Confira o e-mail.')).toBeVisible()
    await expectThumbSized(48, page.getByLabel('E-mail'), page.getByRole('button', { name: 'Receber código' }), page.getByRole('link', { name: 'Continuar com o Google' }))
    await expectNoSideScroll(page)

    await page.getByLabel('E-mail').fill('ana@example.com')
    await page.getByRole('button', { name: 'Receber código' }).click()
    await expect(page.getByRole('button', { name: 'Reenviar em 60 s' })).toBeDisabled()
    await page.getByLabel('Código').fill('12345')
    await page.getByRole('button', { name: 'Entrar' }).click()
    await expect(page.getByText('Informe o código de 6 dígitos.')).toBeVisible()
    await page.getByLabel('Código').fill(goodCode)
    await page.getByRole('button', { name: 'Entrar' }).click()

    await expect(page).toHaveURL(/\/minhas-encomendas$/)
    await expect(page.getByRole('heading', { name: 'Minhas encomendas' })).toBeVisible()
    await expect(page.getByText('Conta: ana@example.com')).toBeVisible()
    const cards = page.locator('a.card')
    await expect(cards).toHaveCount(2)
    await expect(cards.first()).toContainText('P-0231')
    await expect(cards.first()).toContainText('Em produção')
    await expect(cards.first()).toContainText('Entrega prevista sáb., 12/12/2026')
    await expect(cards.first()).toContainText('Falta R$ 120,00')
    await expect(cards.last()).toContainText('Aguardando o sinal')
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Solar Norte' }), cards.first(), page.getByRole('button', { name: 'Sair' }), page.getByLabel('Seu nome'))

    await page.getByRole('button', { name: 'Solar Norte' }).click()
    await expect(cards).toHaveCount(1)
    await page.getByRole('button', { name: 'Todas' }).click()
    await expect(cards).toHaveCount(2)

    // A reload keeps the client signed in: the refresh cookie brings the session back.
    await page.reload()
    await expect(cards).toHaveCount(2)

    await cards.first().click()
    await expect(page.getByRole('heading', { name: 'Pedido P-0231' })).toBeVisible()
    await expect(page.getByText('2× Espelho retrovisor')).toBeVisible()
    await expectNoSideScroll(page)
    await page.getByRole('link', { name: 'Minhas encomendas' }).first().click()

    await page.getByLabel('Seu nome').fill('Ana Maria')
    await page.getByRole('button', { name: 'Salvar' }).click()
    await expect(page.getByText('Nome salvo.')).toBeVisible()
    expect(client.names).toEqual(['Ana Maria'])

    await page.getByRole('button', { name: 'Sair' }).click()
    await expect(page.getByText('Você saiu da sua conta.')).toBeVisible()
    await expect(cards).toHaveCount(0)
    expect(client.signedIn).toBe(false)
  })

  test('Google is a link to the conta host on a store page, and signs in there and comes back', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page)
    await page.goto('/entrar')

    const google = page.getByRole('link', { name: 'Continuar com o Google' })
    const href = await google.getAttribute('href')
    expect(href).toMatch(new RegExp(`^${conta}/entrar\\?volta=`))
    expect(decodeURIComponent(href ?? '')).toContain('volta=http://altarpm.localhost:4174/entrar')
    // The store page itself never loads the Google script.
    await expect(page.locator('script[src*="accounts.google.com"]')).toHaveCount(0)

    await page.goto(href ?? '')
    await expect(page).toHaveURL(new RegExp(`^${conta}/entrar`))
    await expect(page.locator('script[src*="accounts.google.com"]')).toHaveCount(1)
    await expectNoSideScroll(page)
    const button = page.getByRole('button', { name: 'Continuar com o Google' })
    await expect(button).toBeVisible()
    await expectThumbSized(44, button)
    await button.click()

    // Back on the store's Entrar, which sees the session and goes on to Minhas encomendas.
    await expect(page).toHaveURL('http://altarpm.localhost:4174/minhas-encomendas')
    expect(client.googleLogins).toEqual([{ idToken: 'e2e-id-token', nonce: 'e2e-nonce' }])
    // The shared cookie gave the store page its session.
    await expect(page.locator('a.card')).toHaveCount(2)
  })

  test('on the conta host, a volta that is not a store page of this domain is ignored', async ({ page }) => {
    await mockStore(page)
    await mockClient(page)
    await page.goto(`${conta}/entrar?volta=${encodeURIComponent('https://evil.example/')}`)

    await page.getByLabel('E-mail').fill('ana@example.com')
    await page.getByRole('button', { name: 'Receber código' }).click()
    await page.getByLabel('Código').fill(goodCode)
    await page.getByRole('button', { name: 'Entrar' }).click()

    await expect(page).toHaveURL(`${conta}/minhas-encomendas`)
    await expect(page.locator('a.card')).toHaveCount(2)
  })

  test('the conta host opens only Minhas encomendas and Entrar', async ({ page }) => {
    await mockStore(page)
    await mockClient(page, { signedIn: true })
    await page.goto(`${conta}/monte`)

    await expect(page).toHaveURL(`${conta}/minhas-encomendas`)
    await expect(page.getByRole('heading', { name: 'Minhas encomendas' })).toBeVisible()
    await expectNoSideScroll(page)
  })
})
