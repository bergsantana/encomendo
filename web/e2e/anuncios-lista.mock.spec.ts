import { expect, test } from '@playwright/test'

import { mockAnuncios } from './anuncios-lista-mock'

// Anúncios at desktop size (ADR 0043, phase 2): the list, "Novo anúncio" in
// three steps, and the ad's page. Against `vite preview` with the API mocked
// (e2e/anuncios-lista-mock.ts, written from docs/api/openapi.yaml), so this spec
// runs in CI with no stack. The phone sizes are in phone-anuncios-lista.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Anúncios with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the list shows each ad with its status, spends and result, and filters by status', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/anuncios')

    await expect(page.getByRole('heading', { name: 'Anúncios', level: 1 })).toBeVisible()
    const rows = page.getByRole('table', { name: 'Anúncios da loja' }).getByRole('row')
    await expect(rows).toHaveCount(3)
    await expect(rows.nth(1)).toContainText('Banco Scrambler')
    await expect(rows.nth(1)).toContainText('Ativo')
    await expect(rows.nth(1)).toContainText('R$ 25,00 por dia')
    await expect(rows.nth(1)).toContainText('1.234 cliques')
    await expect(rows.nth(2)).toContainText('12 conversas')

    await page.getByLabel('Status').selectOption('paused')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(1)).toContainText('Conversa Kit')
    await expect(page.getByText('Atualizado às 11:00.')).toBeVisible()
  })

  test('"Novo anúncio" in three steps ends on the ad in review', async ({ page }) => {
    const mock = await mockAnuncios(page)
    await page.goto('/anuncios')
    await page.getByRole('button', { name: 'Novo anúncio' }).click()

    await expect(page.getByText('1 de 3')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'O que anunciar', level: 2 })).toBeVisible()
    await page.getByLabel('Um item').check()
    await page.getByRole('button', { name: 'Buscar item' }).click()
    await page.getByRole('dialog', { name: 'Buscar item' }).getByRole('button', { name: /Banco de couro Scrambler/ }).click()
    await expect(page.getByLabel('Foto 1')).toBeChecked()
    await page.getByLabel('Texto do anúncio').fill('Banco de couro feito sob medida.')
    // The preview beside the fields shows the text as it is typed.
    await expect(page.getByRole('region', { name: 'Prévia do anúncio' })).toContainText('Banco de couro feito sob medida.')
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByText('2 de 3')).toBeVisible()
    await page.getByRole('radio', { name: /Conversar no WhatsApp/ }).check()
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByText('3 de 3')).toBeVisible()
    await expect(page.getByText('Mínimo da Meta: R$ 6,00 por dia.')).toBeVisible()
    await expect(page.getByText('Manaus, Amazonas', { exact: true })).toBeVisible()
    await page.getByLabel('Orçamento por dia (R$)').fill('25,00')
    await page.getByLabel('Sem data para terminar').uncheck()
    await page.getByLabel('Começa em').fill('2026-12-10')
    await page.getByLabel('Termina em').fill('2026-12-29')
    await expect(page.getByRole('status').getByText('Até R$ 500,00 em 20 dias')).toBeVisible()
    // The review reads the ad back, above the button that sends it.
    const review = page.getByRole('region', { name: 'Revise antes de criar' })
    await expect(review).toContainText('R$ 25,00 por dia')
    await expect(review).toContainText('Manaus, Amazonas · 10 km')
    await expect(review).toContainText('Até R$ 500,00 em 20 dias')
    await page.getByRole('button', { name: 'Criar anúncio' }).click()

    await expect(page.getByText('Anúncio enviado. A Meta vai analisar antes de mostrar.')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Banco de couro Scrambler', level: 1 })).toBeVisible()
    await expect(page.getByText('Em análise pela Meta', { exact: true })).toBeVisible()
    expect(mock.creates).toHaveLength(1)
    expect(mock.creates[0]?.key).toBeTruthy()
    expect(mock.creates[0]?.body).toMatchObject({ kind: 'whatsapp', dailyBudget: { cents: 2500, currency: 'BRL' }, schedule: { start: '2026-12-10', end: '2026-12-29' } })
  })

  test('the ad\'s page pauses it and asks before it ends it', async ({ page }) => {
    const mock = await mockAnuncios(page)
    await page.goto('/anuncios')
    await page.getByRole('link', { name: 'Banco Scrambler' }).click()

    await expect(page.getByRole('heading', { name: 'Banco Scrambler', level: 1 })).toBeVisible()
    await expect(page.getByText('No ar.')).toBeVisible()
    await expect(page.getByRole('table', { name: 'Resultados por dia' }).getByRole('row')).toHaveCount(4)
    await page.getByRole('button', { name: 'Pausar' }).click()
    await expect(page.getByText('Anúncio pausado.')).toBeVisible()
    await expect(page.getByText('Pausado. Não gasta enquanto estiver pausado.')).toBeVisible()

    await page.getByRole('button', { name: 'Encerrar' }).click()
    const dialog = page.getByRole('dialog', { name: 'Encerrar o anúncio?' })
    await expect(dialog).toContainText('Ele para de vez e não pode ser retomado.')
    await dialog.getByRole('button', { name: 'Voltar' }).click()
    await expect(dialog).toBeHidden()
    expect(mock.actions).toEqual(['pause'])
  })

  test('the budget limit says the hour in the store\'s time zone', async ({ page }) => {
    const mock = await mockAnuncios(page)
    mock.budgetLimit = true
    await page.goto(`/anuncios/${mock.ads[0]?.id}`)

    await page.getByRole('button', { name: 'Mudar orçamento' }).click()
    const dialog = page.getByRole('dialog', { name: 'Mudar orçamento' })
    await expect(dialog.getByText('Mínimo da Meta: R$ 6,00 por dia.')).toBeVisible()
    await dialog.getByLabel('Novo orçamento por dia (R$)').fill('30,00')
    await dialog.getByRole('button', { name: 'Salvar' }).click()

    await expect(dialog.getByText('A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às 13:40.')).toBeVisible()
  })

  test('the Funcionário reads the list and the ad with no buttons', async ({ page }) => {
    const mock = await mockAnuncios(page, { role: 'staff' })
    await page.goto('/anuncios')

    await expect(page.getByRole('table', { name: 'Anúncios da loja' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Novo anúncio' })).toHaveCount(0)
    await page.goto(`/anuncios/${mock.ads[0]?.id}`)
    await expect(page.getByRole('heading', { name: 'Banco Scrambler', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Pausar' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Mudar orçamento' })).toHaveCount(0)
  })
})
