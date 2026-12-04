import { expect, test } from '@playwright/test'

import { mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// "/privacidade" of a store (ADR 0043, phase 3): Encomendo's approved privacy
// notice with the store's data filled in, against `vite preview` with the API
// mocked (e2e/store-mock.ts), in two projects: `store` at desktop width and
// `store-phone` at 390 x 844 with touch. The text itself is checked word for
// word against docs/product/privacy-notice.md by the store app's unit tests.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const noite = {
  ground: '#12161C', section: '#1A2029', surface: '#222A35', text: '#EEF2F6', muted: '#A9B4C2',
  accent: '#3FB68B', button: '#3FB68B', buttonText: '#0B1210', link: '#7CD3B0',
  header: '#0B0E13', headerText: '#EEF2F6', footer: '#0B0E13', footerText: '#C9D2DC',
}

test.describe('the privacy notice, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('shows the approved notice with the store\'s data, in a column that never scrolls sideways', async ({ page }) => {
    await mockStore(page)
    await page.goto('/privacidade')

    await expect(page).toHaveTitle('Aviso de privacidade — Alta RPM')
    await expect(page.getByRole('heading', { name: 'Alta RPM', level: 1 })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM', level: 2 })).toBeVisible()
    await expect(page.getByText('Atualizado em 4 de dezembro de 2026.')).toBeVisible()
    await expect(page.getByText('CNPJ: 12.345.678/0001-95.')).toBeVisible()
    await expect(page.getByText('apagado em até 12 meses depois do último contato.')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Seus direitos (LGPD, art. 18)', level: 3 })).toBeVisible()
    await expect(page.getByRole('link', { name: '(92) 99123-4567' })).toHaveAttribute('href', 'https://wa.me/5592991234567')
    await expect(page.getByRole('link', { name: 'contato@altarpm.com.br' })).toBeVisible()
    await expectNoSideScroll(page)

    const back = page.getByRole('link', { name: 'Voltar para a loja' })
    await expectThumbSized(48, back)
    await back.click()
    await expect(page.getByText('Escolha um kit montado pela loja.')).toBeVisible()
  })

  test('leaves out what the store does not have, and shows no CNPJ it was not given', async ({ page }) => {
    await mockStore(page, { privacy: { cnpj: undefined, email: undefined } })
    await page.goto('/privacidade')

    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM' })).toBeVisible()
    await expect(page.getByText('CNPJ:')).toHaveCount(0)
    await expect(page.getByText('E-mail:', { exact: false })).toHaveCount(0)
    await expect(page.getByText('(se houver)')).toHaveCount(0)
    await expect(page.getByText('decide como os seus dados são usados (controladora).')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('opens while the store page is off the air, with no way back and no cart', async ({ page }) => {
    await mockStore(page, { published: false, header: { brand: 'logo_name', links: [{ label: 'Kits prontos', target: 'kits' }], cart: 'icon_text', cartLabel: 'Meu carrinho' } })
    await page.goto('/privacidade')

    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM', level: 2 })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Voltar para a loja' })).toHaveCount(0)
    await expect(page.getByText('Loja em preparação')).toHaveCount(0)
    await expect(page.getByRole('link', { name: /Meu carrinho/ })).toHaveCount(0)
    await expect(page.getByRole('navigation', { name: 'Seções da loja' })).toHaveCount(0)
    await expect(page.locator('.cart-bar')).toHaveCount(0)
    await expectNoSideScroll(page)
  })

  test('takes the store\'s colours: the text reads in the page\'s own ink on a dark theme', async ({ page }) => {
    await mockStore(page, { theme: { preset: 'noite', colours: noite } })
    await page.goto('/privacidade')

    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM', level: 2 })).toHaveCSS('color', 'rgb(238, 242, 246)')
    await expect(page.locator('article.privacy')).toHaveCSS('color', 'rgb(238, 242, 246)')
  })

  test('says it could not load and loads again on "Tentar de novo"', async ({ page }) => {
    const store = await mockStore(page, { privacy: { failing: true } })
    await page.goto('/privacidade')

    await expect(page.getByText('Não foi possível carregar o aviso. Tente de novo.')).toBeVisible()
    const retry = page.getByRole('button', { name: 'Tentar de novo' })
    await expectThumbSized(48, retry)
    store.privacyWorks()
    await retry.click()

    await expect(page.getByRole('heading', { name: 'Aviso de privacidade — Alta RPM', level: 2 })).toBeVisible()
  })

  test('an unknown address shows the store page\'s own "Loja não encontrada"', async ({ page }) => {
    await mockStore(page, { notFound: true })
    await page.goto('/privacidade')

    await expect(page.getByRole('heading', { name: 'Loja não encontrada.' })).toBeVisible()
  })
})
