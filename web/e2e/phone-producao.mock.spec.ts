import { expect, test } from '@playwright/test'

import { mockProducao } from './producao-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Produção at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like producao.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/producao-mock.ts), so it
// needs no stack; phone-estoque-producao.spec.ts runs the same sizes against
// the real stack. The board is a workshop screen: 18 px text, 56 px targets
// and a 64 px main move. One column shows at a time, the columns are tabs, and
// nothing scrolls sideways.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const mesa = 'Mesa de jantar com um nome bem comprido de proposito'

test.describe('Produção at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs (producao.spec.ts, phone-estoque-producao.spec.ts)')

  test('the menu drawer leads to Produção, which shows one column at a time', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Produção', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Produção', exact: true })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expectNoSideScroll(page)

    const tabs = page.getByRole('tablist', { name: 'Colunas do quadro' })
    await expect(tabs).toBeVisible()
    await expect(tabs.getByRole('tab')).toHaveCount(4)
    await expect(tabs.getByRole('tab', { name: /^Na fila/ })).toHaveAttribute('aria-selected', 'true')
    // Only the selected column is on screen.
    await expect(page.getByRole('article')).toHaveCount(1)
    await expect(page.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()
    await expect(page.getByRole('article', { name: '1× Cadeira' })).toBeHidden()

    await tabs.getByRole('tab', { name: /^Corte/ }).click()
    await expect(page.getByRole('article', { name: '1× Cadeira' })).toBeVisible()
    await expect(page.getByRole('article', { name: `2× ${mesa}` })).toBeHidden()
    await expectNoSideScroll(page)
  })

  test('the card is built at workshop sizes: 18 px text, 56 px targets and a 64 px main move', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')

    const card = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(card.getByText('Sem responsável')).toBeVisible()
    await expectNoSideScroll(page)
    await expect(page.locator('section.producao')).toHaveClass(/enc-workshop/)

    const start = card.getByRole('button', { name: /^Iniciar/ })
    const choose = card.getByRole('button', { name: /^Escolher responsável/ })
    await expectThumbSized(56, choose, page.getByLabel('Todos', { exact: true }), page.getByLabel('Minhas', { exact: true }), page.getByRole('tab', { name: 'Quadro' }), page.getByRole('tab', { name: 'Semanas' }))
    const main = await start.evaluate((node) => ({ height: node.getBoundingClientRect().height, size: Number.parseFloat(getComputedStyle(node).fontSize) }))
    expect(main.height, 'Iniciar is 64 px tall').toBeGreaterThanOrEqual(64)
    expect(main.size, 'Iniciar text size in px').toBeGreaterThanOrEqual(18)
    for (const text of [card.getByText('Previsto: 08/12/2026'), card.getByText('Precisa chegar até 10/12/2026')]) {
      const px = await text.evaluate((node) => Number.parseFloat(getComputedStyle(node).fontSize))
      expect(px, 'text size in px').toBeGreaterThanOrEqual(18)
    }
    // The long name wraps inside the card instead of widening the page.
    const box = await card.boundingBox()
    expect(box?.width ?? 0).toBeLessThanOrEqual(390)
  })

  test('a move updates the column, and the next tab shows the job there', async ({ page }) => {
    const mock = await mockProducao(page, 'owner')
    await page.goto('/producao')

    await page.getByRole('article', { name: `2× ${mesa}` }).getByRole('button', { name: /^Iniciar/ }).click()
    await expect(page.getByRole('status')).toHaveText(`${mesa} em Corte.`)
    expect(mock.moves).toHaveLength(1)
    await expect(page.getByRole('tab', { name: /^Corte/ })).toContainText('2')

    await page.getByRole('tab', { name: /^Corte/ }).click()
    await expect(page.getByRole('article')).toHaveCount(2)
    await expectNoSideScroll(page)
  })

  test('"Com defeito" is a full-screen sheet with its buttons on screen', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')
    await page.getByRole('tab', { name: /^Acabamento/ }).click()
    await page.getByRole('article', { name: '1× Estante' }).getByRole('button', { name: /^Com defeito/ }).click()

    const sheet = await expectSheetFits(page, 'Com defeito', ['Voltar para Corte', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('O que houve?'), sheet.getByRole('button', { name: 'Voltar para Corte' }), sheet.getByRole('button', { name: 'Cancelar' }))
    await sheet.getByLabel('O que houve?').fill('Rachou na lixa')
    await sheet.getByRole('button', { name: 'Voltar para Corte' }).click()
    await expect(sheet).toBeHidden()
    await expect(page.getByRole('status')).toHaveText('Estante voltou para Corte.')
  })

  test('"Escolher responsável" is a full-screen sheet listing the team', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')
    await page.getByRole('article', { name: `2× ${mesa}` }).getByRole('button', { name: /^Escolher responsável/ }).click()

    const sheet = await expectSheetFits(page, 'Escolher responsável', ['Cancelar'])
    await expect(sheet.getByRole('button', { name: /Bruno Lima/ })).toBeVisible()
    await expectThumbSized(48, sheet.getByRole('button', { name: /Bruno Lima/ }), sheet.getByRole('button', { name: 'Cancelar' }))
    await sheet.getByRole('button', { name: /Bruno Lima/ }).click()
    await expect(sheet).toBeHidden()
    await expect(page.getByRole('status')).toHaveText(`Bruno Lima é o responsável por ${mesa}.`)
  })

  test('Quadro shows the capacity of the week above the queue, with a thumb-sized way to Semanas', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')

    const panel = page.locator('section.capacity')
    await expect(panel.getByText('12 de 40 unidades')).toBeVisible()
    await expectThumbSized(56, panel.getByRole('button', { name: 'Ver as próximas semanas' }))
    await expectNoSideScroll(page)
  })

  test('Semanas fits the screen, with this week marked', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao?tab=semanas')

    await expect(page.getByRole('heading', { name: 'Semana de 30/11/2026 a 06/12/2026' })).toBeVisible()
    await expect(page.getByText('Esta semana', { exact: true })).toBeVisible()
    await expect(page.getByText('12 de 40 unidades')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('Configurações: the stage rows and the capacity fit the screen with thumb-sized controls', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/configuracoes')

    const stages = page.getByRole('group', { name: 'Etapas da produção' })
    await expect(stages.getByLabel('Etapa 1', { exact: true })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(
      48,
      page.getByLabel('Capacidade por semana'),
      stages.getByLabel('Etapa 1', { exact: true }),
      stages.getByRole('button', { name: 'Subir etapa 2' }),
      stages.getByRole('button', { name: 'Descer etapa 1' }),
      stages.getByRole('button', { name: 'Remover etapa 1' }),
      stages.getByRole('button', { name: 'Nova etapa' }),
    )
  })

  test('a Visualizador has the board in tabs and no action', async ({ page }) => {
    await mockProducao(page, 'viewer')
    await page.goto('/producao')

    await expect(page.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()
    await expect(page.getByRole('article').getByRole('button')).toHaveCount(0)
    await expectNoSideScroll(page)
  })
})
