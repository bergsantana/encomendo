import { expect, test } from '@playwright/test'

import { mockPedidosHoje } from './pedidos-hoje-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// The order list, Novo pedido and Hoje at phone size (ADR 0029), in the `phone`
// project: 390 x 844 with touch, then the narrow 320 px. Against `vite preview`
// with the API mocked (e2e/pedidos-hoje-mock.ts). Nothing may scroll sideways,
// every control a thumb hits is 48 px tall, each order is a labelled card and
// "Resumo" comes before the buttons that save.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Pedidos, Novo pedido and Hoje at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  for (const width of [390, 320]) {
    test(`Pedidos at ${width} px: labelled cards, the delay warning beside the status, nothing sideways`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await mockPedidosHoje(page)
      await page.goto('/pedidos')

      const card = page.getByRole('row', { name: /P-0232/ })
      // The caption is drawn by CSS from the cell's label, so the label is what the card is read by.
      await expect(card.locator('td[data-label="Entrega prevista"]')).toHaveText('10/12/2026')
      await expect(card.getByText('Atrasada')).toBeVisible()
      await expect(page.getByRole('tab', { name: 'Ativos' })).toBeInViewport()
      await expectThumbSized(48, page.getByRole('link', { name: 'P-0232' }), page.getByRole('button', { name: 'Novo pedido' }), page.getByLabel('Buscar por número ou cliente'), page.getByRole('tab', { name: 'Ativos' }))
      await expectNoSideScroll(page)
    })

    test(`Novo pedido at ${width} px: one column, "Resumo" before the buttons, nothing sideways`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await mockPedidosHoje(page)
      await page.goto('/pedidos/novo')
      await page.getByLabel('Buscar cliente').fill('joao')
      await page.getByRole('button', { name: /João Pereira/ }).click()
      await page.getByRole('button', { name: 'Adicionar item' }).click()
      await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).first().click()

      const summary = page.getByRole('region', { name: 'Resumo' })
      await expect(summary.getByText('20/12/2026')).toBeVisible()
      const shown = await summary.boundingBox()
      const main = await page.getByRole('button', { name: 'Salvar e enviar ao cliente' }).boundingBox()
      expect(shown && main && main.y > shown.y + shown.height).toBe(true)
      await expectThumbSized(48, page.getByRole('button', { name: 'Salvar e enviar ao cliente' }), page.getByRole('button', { name: 'Salvar rascunho' }), page.getByRole('button', { name: 'Cancelar' }))
      await expectNoSideScroll(page)
    })

    test(`Hoje at ${width} px: the alert, its date and its verb stack, and nothing goes sideways`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await mockPedidosHoje(page)
      await page.goto('/hoje')

      const late = page.getByRole('link', { name: /P-0232 Carlos/ })
      await expect(late).toContainText('Entrega 10/12/2026')
      await expectThumbSized(48, late)
      await expectNoSideScroll(page)
    })
  }
})
