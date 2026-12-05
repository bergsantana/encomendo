import { expect, test } from '@playwright/test'

import { mockEstoque } from './estoque-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu, stockRowAction } from './support'

// Estoque at phone size (ADR 0029), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like estoque.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/estoque-mock.ts), so it needs
// no stack; phone-estoque-producao.spec.ts runs the same sizes against the real
// stack. Every screen must fit the width, every control a thumb hits must be
// 48 px tall (56 px in Contagem, the workshop screen), the sheets are
// full-screen with their buttons on screen, and the table is a list of cards.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const camiseta = 'Camiseta com um nome bem comprido de proposito'

test.describe('Estoque at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs (estoque.spec.ts, phone-estoque-producao.spec.ts)')

  test('the menu drawer leads to Estoque, and Itens are cards that fit the screen', async ({ page }) => {
    await mockEstoque(page, 'admin')
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Estoque', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Estoque', exact: true })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expect(page.getByText('Caneca branca').first()).toBeVisible()
    await expectNoSideScroll(page)

    const rows = page.locator('tbody tr')
    await expect(rows).toHaveCount(3)
    await expect(rows.first()).toHaveCSS('display', 'flex')
    const card = rows.first()
    for (const label of ['Em estoque', 'Reservado', 'Disponível', 'Mínimo']) await expect(card.locator(`td[data-label="${label}"]`), label).toHaveCount(1)
    // The header row stays for screen readers.
    await expect(page.getByRole('columnheader', { name: 'Disponível' })).toHaveCount(1)
    // A long name wraps inside the card instead of widening the page.
    await expect(card.getByText('Estoque baixo')).toHaveCount(0)
    await expect(rows.nth(1).getByText('Estoque baixo')).toBeVisible()

    await expectThumbSized(
      48,
      page.getByLabel('Buscar item'),
      page.getByLabel('Todos', { exact: true }),
      page.getByLabel('Estoque baixo', { exact: true }),
      page.getByRole('button', { name: 'Entrada', exact: true }),
      page.getByRole('tab', { name: 'Itens' }),
      page.getByRole('tab', { name: 'Contagem' }),
      ...(await card.getByRole('button').all()),
    )

    // The row shows "Entrada", "Movimentos" and "Mais ações"; the other three actions are thumb targets in its menu.
    await expect(card.getByRole('button')).toHaveCount(3)
    await expect(card.getByRole('button', { name: /^Movimentos/ })).toBeVisible()
    await card.getByRole('button', { name: /^Mais ações/ }).click()
    const menuItems = card.locator('.enc-action-menu__panel').getByRole('button')
    await expect(menuItems).toHaveText(['Ajustar', 'Estoque mínimo', 'Repor estoque'])
    await expectThumbSized(48, ...(await menuItems.all()))
    await expectNoSideScroll(page)
    await card.getByRole('button', { name: /^Mais ações/ }).click()
  })

  test('the sheets are full screen with their buttons on screen', async ({ page }) => {
    await mockEstoque(page, 'admin')
    await page.goto('/estoque')
    await expect(page.locator('tbody tr')).toHaveCount(3)
    const first = page.locator('tbody tr').first()

    await stockRowAction(page, first, 'Ajustar')
    let sheet = await expectSheetFits(page, 'Ajustar', ['Salvar ajuste', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('Nova quantidade em estoque'), sheet.getByLabel('Motivo'), sheet.getByLabel('Observação'), sheet.getByRole('button', { name: 'Salvar ajuste' }), sheet.getByRole('button', { name: 'Cancelar' }))
    await sheet.getByRole('button', { name: 'Cancelar' }).click()
    await expect(sheet).toBeHidden()

    await stockRowAction(page, first, 'Estoque mínimo')
    sheet = await expectSheetFits(page, 'Estoque mínimo', ['Salvar', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('Avisar quando o disponível ficar abaixo de'), sheet.getByRole('button', { name: 'Salvar', exact: true }))
    await sheet.getByRole('button', { name: 'Cancelar' }).click()

    await stockRowAction(page, first, 'Repor estoque')
    sheet = await expectSheetFits(page, 'Repor estoque', ['Adicionar a Compras', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('Quantidade'), sheet.getByRole('button', { name: 'Adicionar a Compras' }))
    await sheet.getByRole('button', { name: 'Cancelar' }).click()

    await stockRowAction(page, first, 'Movimentos')
    sheet = await expectSheetFits(page, `Movimentos de ${camiseta} · Tamanho: M`, ['Fechar'])
    await expect(sheet.getByText('Usado no pedido P-0231')).toBeVisible()
    // The movements are cards too, with their column names.
    await expect(sheet.locator('tbody tr').first().locator('td[data-label="Quantidade"]')).toHaveText('−1')
    await expectThumbSized(48, sheet.getByRole('button', { name: 'Fechar' }))
    await sheet.getByRole('button', { name: 'Fechar' }).click()

    await page.getByRole('button', { name: 'Entrada', exact: true }).click()
    sheet = await expectSheetFits(page, 'Entrada', ['Registrar entrada', 'Cancelar'])
    await sheet.getByRole('button', { name: camiseta }).click()
    await expect(sheet.getByLabel('Tamanho')).toBeVisible()
    await expectThumbSized(48, sheet.getByLabel('Tamanho'), sheet.getByLabel('Quantidade'), sheet.getByLabel('Observação'), sheet.getByRole('button', { name: 'Registrar entrada' }), sheet.getByRole('button', { name: 'Trocar item' }))
    await expectSheetFits(page, 'Entrada', ['Registrar entrada', 'Cancelar'])
  })

  test('Contagem is the workshop screen: 18 px text, 56 px targets and a 64 px "Salvar contagem"', async ({ page }) => {
    const mock = await mockEstoque(page, 'admin')
    await page.goto('/estoque?tab=contagem')

    const count = page.locator('section.count')
    await expect(count.getByText('Caneca branca')).toBeVisible()
    await expectNoSideScroll(page)
    await expect(count).toHaveClass(/enc-workshop/)

    const mug = count.locator('li.row', { hasText: 'Caneca branca' })
    await mug.getByLabel('Contado').fill('17')
    await expect(mug.getByText('−3')).toBeVisible()
    const save = count.getByRole('button', { name: 'Salvar contagem (1 diferença)' })
    await expectThumbSized(56, mug.getByLabel('Contado'), count.getByLabel('Buscar item'), save)
    const { height, size } = await save.evaluate((node) => ({ height: node.getBoundingClientRect().height, size: Number.parseFloat(getComputedStyle(node).fontSize) }))
    expect(height, 'Salvar contagem is 64 px tall').toBeGreaterThanOrEqual(64)
    expect(size, 'Salvar contagem text size in px').toBeGreaterThanOrEqual(18)
    for (const text of [count.getByText('Conte o que está na prateleira.'), mug.getByText('Em estoque: 20')]) {
      const px = await text.evaluate((node) => Number.parseFloat(getComputedStyle(node).fontSize))
      expect(px, 'text size in px').toBeGreaterThanOrEqual(18)
    }
    // The button stays on screen however long the list.
    await expect(save).toBeInViewport({ ratio: 1 })

    await save.click()
    await expect(count.getByRole('status')).toHaveText('Contagem salva: 1 item ajustado.')
    expect(mock.counts).toHaveLength(1)
  })

  test('a Funcionário has the list and Movimentos only, still in cards', async ({ page }) => {
    await mockEstoque(page, 'staff')
    await page.goto('/estoque')

    await expect(page.locator('tbody tr')).toHaveCount(3)
    await expectNoSideScroll(page)
    await expect(page.getByRole('button', { name: 'Entrada', exact: true })).toHaveCount(0)
    await expect(page.getByRole('tab', { name: 'Contagem' })).toHaveCount(0)
    await expectThumbSized(48, ...(await page.locator('tbody tr').first().getByRole('button').all()))
  })
})
