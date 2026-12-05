import { expect, test } from '@playwright/test'

import { mockEstoque } from './estoque-mock'
import { stockRowAction } from './support'

// Estoque at desktop size, against `vite preview` with the API mocked
// (e2e/estoque-mock.ts, written from docs/api/openapi.yaml), so this spec runs
// in CI with no stack; estoque.spec.ts runs the flow against the real stack.
// The phone sizes are in phone-estoque.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const camiseta = 'Camiseta com um nome bem comprido de proposito'

test.describe('Estoque with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs (estoque.spec.ts, phone-estoque-producao.spec.ts)')

  test('an admin finds Estoque in the menu, reads the list and filters the low items', async ({ page }) => {
    await mockEstoque(page, 'admin')
    await page.goto('/estoque')

    const menu = page.getByRole('navigation', { name: 'Menu principal' })
    await expect(menu.getByRole('link', { name: 'Estoque', exact: true })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Estoque', exact: true })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: 'Disponível' })).toBeVisible()
    await expect(page.locator('tbody tr')).toHaveCount(3)
    // The badge is icon and word, and only on the item below its minimum.
    await expect(page.locator('tbody tr', { hasText: 'Tamanho: G' }).getByText('Estoque baixo')).toBeVisible()
    await expect(page.locator('tbody tr', { hasText: 'Tamanho: M' }).getByText('Estoque baixo')).toHaveCount(0)

    await page.getByLabel('Estoque baixo', { exact: true }).check()
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await page.getByLabel('Todos', { exact: true }).check()
    await expect(page.locator('tbody tr')).toHaveCount(3)
  })

  test('Entrada adds to the stock and says what it did', async ({ page }) => {
    const mock = await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await page.getByRole('button', { name: 'Entrada', exact: true }).click()

    const sheet = page.getByRole('dialog', { name: 'Entrada', exact: true })
    await sheet.getByRole('button', { name: camiseta }).click()
    await sheet.getByLabel('Tamanho').selectOption({ label: 'M' })
    await sheet.getByLabel('Quantidade').fill('4')
    await sheet.getByRole('button', { name: 'Registrar entrada' }).click()

    await expect(page.getByRole('status')).toHaveText(`Entrada registrada: 4× ${camiseta} · Tamanho: M.`)
    await expect(page.locator('tbody tr', { hasText: 'Tamanho: M' }).locator('td').first()).toHaveText('14')
    expect(mock.entries).toHaveLength(1)
  })

  test('Ajustar refuses the same quantity, then sets the new one with a reason', async ({ page }) => {
    const mock = await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await stockRowAction(page, 'Caneca branca', 'Ajustar')

    const sheet = page.getByRole('dialog', { name: 'Ajustar', exact: true })
    await sheet.getByLabel('Motivo').selectOption('damage')
    await sheet.getByRole('button', { name: 'Salvar ajuste' }).click()
    await expect(sheet.getByText('A quantidade é a mesma de agora.')).toBeVisible()

    await sheet.getByLabel('Nova quantidade em estoque').fill('18')
    await sheet.getByRole('button', { name: 'Salvar ajuste' }).click()
    await expect(page.getByRole('status')).toHaveText('Estoque ajustado: Caneca branca agora tem 18.')
    expect(mock.adjustments).toEqual([expect.objectContaining({ onHand: 18, reason: 'damage', version: 3 })])
  })

  test('Movimentos shows each movement by its name', async ({ page }) => {
    await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await stockRowAction(page, 'Caneca branca', 'Movimentos')

    const sheet = page.getByRole('dialog', { name: 'Movimentos de Caneca branca', exact: true })
    await expect(sheet.getByText('Usado no pedido P-0231')).toBeVisible()
    await expect(sheet.getByText('Recebido (C-0012)')).toBeVisible()
    await expect(sheet.getByText('Ajuste: Perda')).toBeVisible()
    await sheet.getByRole('button', { name: 'Fechar' }).click()
    await expect(sheet).toBeHidden()
  })

  test('Repor estoque adds a line to Compras and offers "Ver em Compras"', async ({ page }) => {
    const mock = await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await stockRowAction(page, 'Caneca branca', 'Repor estoque')

    const sheet = page.getByRole('dialog', { name: 'Repor estoque', exact: true })
    await expect(sheet.getByText('Entra em Compras para Couros Paulista.')).toBeVisible()
    await sheet.getByRole('button', { name: 'Adicionar a Compras' }).click()

    await expect(page.getByRole('status')).toContainText('1× Caneca branca adicionado a Compras.')
    await expect(page.getByRole('link', { name: 'Ver em Compras' })).toBeVisible()
    expect(mock.restocks).toHaveLength(1)
  })

  test('Contagem shows the differences and saves only them', async ({ page }) => {
    const mock = await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await page.getByRole('tab', { name: 'Contagem' }).click()

    await expect(page.getByText('Nenhuma diferença para salvar.')).toBeVisible()
    const mug = page.locator('li.row', { hasText: 'Caneca branca' })
    await mug.getByLabel('Contado').fill('18')
    await expect(mug.getByText('−2')).toBeVisible()
    await page.getByRole('button', { name: 'Salvar contagem (1 diferença)' }).click()

    await expect(page.getByRole('status')).toHaveText('Contagem salva: 1 item ajustado.')
    await expect(mug.getByText('Em estoque: 18')).toBeVisible()
    expect(mock.counts).toHaveLength(1)
  })

  test('Contagem uses the admin sizes on a desktop: 14 px text, 38 px controls', async ({ page }) => {
    await mockEstoque(page, 'admin')
    await page.goto('/estoque?tab=contagem')

    const count = page.locator('section.count')
    await expect(count.getByText('Caneca branca')).toBeVisible()
    await expect(count).toHaveClass(/enc-workshop/)
    const mug = count.locator('li.row', { hasText: 'Caneca branca' })
    await mug.getByLabel('Contado').fill('17')
    const save = count.getByRole('button', { name: 'Salvar contagem (1 diferença)' })
    for (const control of [mug.getByLabel('Contado'), count.getByLabel('Buscar item'), save]) {
      const height = await control.evaluate((node) => node.getBoundingClientRect().height)
      expect(height, 'control height in px').toBeLessThanOrEqual(40)
    }
    for (const text of [count.getByText('Conte o que está na prateleira.'), mug.getByText('Em estoque: 20'), save]) {
      const px = await text.evaluate((node) => Number.parseFloat(getComputedStyle(node).fontSize))
      expect(px, 'text size in px').toBe(14)
    }
    await expect(page.getByRole('heading', { level: 1 })).toHaveCSS('font-size', '32px')
  })

  test('a Funcionário only reads: Movimentos, and no Entrada, no actions, no Contagem', async ({ page }) => {
    await mockEstoque(page, 'staff')
    await page.goto('/estoque')

    await expect(page.locator('tbody tr')).toHaveCount(3)
    await expect(page.getByRole('button', { name: 'Entrada', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /^Ajustar/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /^Repor estoque/ })).toHaveCount(0)
    await expect(page.getByRole('tab', { name: 'Contagem' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /^Movimentos/ })).toHaveCount(3)
  })
})
