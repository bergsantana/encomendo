import { expect, test } from '@playwright/test'

import { mockClient } from './store-client-mock'
import { mockStore } from './store-mock'
import { expectNoSideScroll, expectThumbSized } from './support'

// "Excluir minha conta" in Minhas encomendas, against `vite preview` with the
// API mocked (e2e/store-client-mock.ts), at desktop width and at 390 x 844.
// The real server is covered by the real-stack specs of milestone 8.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('deleting the client account, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('asks first, keeps the keyboard on "Cancelar", and a "Cancelar" changes nothing', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page, { signedIn: true })
    await page.goto('/minhas-encomendas')
    await expect(page.locator('a.card')).toHaveCount(2)

    const leave = page.getByRole('button', { name: 'Sair' })
    const remove = page.getByRole('button', { name: 'Excluir minha conta' })
    const leaveBox = await leave.boundingBox()
    const removeBox = await remove.boundingBox()
    expect(removeBox?.y ?? 0).toBeGreaterThan(leaveBox?.y ?? 0)
    await expectThumbSized(48, remove)

    await remove.click()
    const dialog = page.getByRole('dialog', { name: 'Excluir sua conta?' })
    await expect(dialog).toContainText('Suas encomendas saem desta lista, mas continuam nas lojas. Os links de acompanhamento que você recebeu continuam funcionando. Isso não pode ser desfeito.')
    await expect(dialog.getByRole('button', { name: 'Cancelar' })).toBeFocused()
    await expectThumbSized(48, dialog.getByRole('button', { name: 'Excluir conta' }), dialog.getByRole('button', { name: 'Cancelar' }))
    await expectNoSideScroll(page)

    await dialog.getByRole('button', { name: 'Cancelar' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.locator('a.card')).toHaveCount(2)
    expect(client.deletions).toBe(0)
  })

  test('deletes, signs out and says so on Entrar', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page, { signedIn: true })
    await page.goto('/minhas-encomendas')
    await expect(page.locator('a.card')).toHaveCount(2)

    await page.getByRole('button', { name: 'Excluir minha conta' }).click()
    await page.getByRole('dialog', { name: 'Excluir sua conta?' }).getByRole('button', { name: 'Excluir conta' }).click()

    await expect(page).toHaveURL(/\/entrar$/)
    await expect(page.getByRole('heading', { name: 'Entrar' })).toBeVisible()
    await expect(page.getByText('Sua conta foi excluída.')).toBeVisible()
    expect(client.deletions).toBe(1)
    expect(client.signedIn).toBe(false)
    await expectNoSideScroll(page)

    // The list is gone for good: Minhas encomendas sends the visitor back to Entrar.
    await page.goto('/minhas-encomendas')
    await expect(page).toHaveURL(/\/entrar\?volta=\/minhas-encomendas$/)
  })

  test('a failure keeps the dialog open with the message', async ({ page }) => {
    await mockStore(page)
    const client = await mockClient(page, { signedIn: true, deleteFails: true })
    await page.goto('/minhas-encomendas')
    await expect(page.locator('a.card')).toHaveCount(2)

    await page.getByRole('button', { name: 'Excluir minha conta' }).click()
    const dialog = page.getByRole('dialog', { name: 'Excluir sua conta?' })
    await dialog.getByRole('button', { name: 'Excluir conta' }).click()

    await expect(dialog.getByRole('alert')).toHaveText('Não foi possível excluir a conta. Tente de novo.')
    await expect(page).toHaveURL(/\/minhas-encomendas$/)
    expect(client.deletions).toBe(0)
    expect(client.signedIn).toBe(true)
  })
})
