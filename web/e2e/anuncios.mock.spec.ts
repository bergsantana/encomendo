import { expect, test } from '@playwright/test'

import { authorizeUrl, mockAnuncios } from './anuncios-mock'

// Configurações › Anúncios (ADR 0043) at desktop size, against `vite preview`
// with the API mocked (e2e/anuncios-mock.ts, written from docs/api/openapi.yaml),
// so this spec runs in CI with no stack. The phone sizes are in
// phone-anuncios.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Anúncios with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the Dono connects: the button sends the browser to Meta', async ({ page }) => {
    const mock = await mockAnuncios(page)
    await page.goto('/configuracoes')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByRole('heading', { name: 'Anúncios', level: 2 })).toBeVisible()
    await expect(ads.getByText('Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram.')).toBeVisible()
    await ads.getByRole('button', { name: 'Conectar a Meta' }).click()

    await expect(page).toHaveURL(authorizeUrl)
    expect(mock.connects).toBe(1)
  })

  test('back from Meta the pickers open, the refused account says why, and the choice is saved', async ({ page }) => {
    const mock = await mockAnuncios(page, { connection: 'choosing' })
    await page.goto('/configuracoes?meta=conectado#anuncios')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByRole('status').filter({ hasText: 'Meta conectada. Agora escolha a página, a conta de anúncios e o conjunto de dados.' })).toBeVisible()
    await expect(page).toHaveURL(/\/configuracoes#anuncios$/)

    await expect(ads.getByRole('option', { name: 'Conta Internacional (não está em reais)' })).toBeDisabled()
    await ads.getByLabel('Página do Facebook').selectOption('1001')
    await ads.getByLabel('Conta de anúncios').selectOption('act_55')
    await ads.getByLabel('Conjunto de dados').selectOption('9001')
    await ads.getByRole('button', { name: 'Salvar' }).click()

    await expect(ads.getByText('Meta conectada.', { exact: true })).toBeVisible()
    await expect(ads.getByText('Alta RPM Acessórios')).toBeVisible()
    await expect(ads.getByText('Conta Alta RPM')).toBeVisible()
    await expect(ads.getByText('Dataset Alta RPM', { exact: true })).toBeVisible()
    expect(mock.choices).toEqual([{ pageId: '1001', adAccountId: 'act_55', datasetId: '9001' }])
  })

  test('the API\'s refusal of an account that is not in reais shows next to the field', async ({ page }) => {
    const mock = await mockAnuncios(page, { connection: 'choosing' })
    await page.goto('/configuracoes')
    const ads = page.getByRole('region', { name: 'Anúncios' })

    // A disabled option cannot be picked, so the refusal is reached by the API alone: the mock answers it for act_77.
    await ads.getByLabel('Página do Facebook').selectOption('1001')
    await ads.getByLabel('Conta de anúncios').evaluate((select: HTMLSelectElement) => {
      const option = [...select.options].find((candidate) => candidate.value === 'act_77')
      if (option) option.disabled = false
    })
    await ads.getByLabel('Conta de anúncios').selectOption('act_77')
    await ads.getByLabel('Conjunto de dados').selectOption('9001')
    await ads.getByRole('button', { name: 'Salvar' }).click()

    await expect(ads.getByText('A conta de anúncios precisa estar em reais (BRL).')).toBeVisible()
    expect(mock.choices).toHaveLength(1)
  })

  test('connected: "Trocar" opens the pickers, and "Desconectar" asks first', async ({ page }) => {
    const mock = await mockAnuncios(page, { connection: 'connected' })
    await page.goto('/configuracoes')
    const ads = page.getByRole('region', { name: 'Anúncios' })

    await expect(ads.getByText('Alta RPM Acessórios')).toBeVisible()
    await ads.getByRole('button', { name: 'Trocar' }).click()
    await expect(ads.getByLabel('Página do Facebook')).toHaveValue('1001')
    await ads.getByRole('button', { name: 'Cancelar' }).click()

    await ads.getByRole('button', { name: 'Desconectar' }).click()
    const dialog = page.getByRole('dialog', { name: 'Desconectar a Meta?' })
    await expect(dialog).toContainText('Os anúncios que já estão no ar continuam na Meta até você pausá-los lá.')
    await dialog.getByRole('button', { name: 'Desconectar' }).click()

    await expect(ads.getByText('Meta desconectada.')).toBeVisible()
    await expect(ads.getByRole('button', { name: 'Conectar a Meta' })).toBeVisible()
    expect(mock.disconnects).toBe(1)
  })

  test('a connection to renew asks to connect again', async ({ page }) => {
    await mockAnuncios(page, { connection: 'needs_reconnect' })
    await page.goto('/configuracoes')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByText('A Meta pediu para conectar de novo.')).toBeVisible()
    await expect(ads.getByRole('button', { name: 'Conectar a Meta' })).toBeVisible()
  })

  test('a refused connection says so once and drops the query', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/configuracoes?meta=recusado#anuncios')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByRole('alert').filter({ hasText: 'A conexão com a Meta foi cancelada.' })).toBeVisible()
    await expect(page).toHaveURL(/\/configuracoes#anuncios$/)
    await page.reload()
    await expect(ads.getByText('A conexão com a Meta foi cancelada.')).toBeHidden()
  })

  test('the Funcionário reads the state with no buttons', async ({ page }) => {
    await mockAnuncios(page, { connection: 'connected', role: 'staff' })
    await page.goto('/configuracoes')

    const ads = page.getByRole('region', { name: 'Anúncios' })
    await expect(ads.getByText('Alta RPM Acessórios')).toBeVisible()
    await expect(ads.getByRole('button')).toHaveCount(0)
  })

  test('with the server switch off the section is not there', async ({ page }) => {
    await mockAnuncios(page, { metaEnabled: false })
    await page.goto('/configuracoes')

    await expect(page.getByRole('heading', { name: 'Configurações', level: 1 })).toBeVisible()
    await expect(page.getByRole('region', { name: 'Anúncios' })).toHaveCount(0)
  })
})
