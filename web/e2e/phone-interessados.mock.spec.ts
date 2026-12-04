import { expect, test } from '@playwright/test'

import { leadIds, mockInteressados } from './interessados-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Interessados at phone size (ADR 0029, 0043), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like interessados.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/interessados-mock.ts).
// Nothing may scroll sideways, every control a thumb hits is 48 px tall, the list
// is made of cards, and the buttons of every sheet stay at the bottom of the screen.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Interessados at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the drawer leads to the list, whose Interessados are cards with a thumb-sized call', async ({ page }) => {
    await mockInteressados(page)
    await page.goto('/hoje')
    // Hoje says how many wait, and "Ver" opens the list on "Novos".
    await expect(page.getByText('1 novo interessado esperando contato.')).toBeVisible()
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Interessados', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Interessados', level: 1 })).toBeVisible()
    const first = page.getByRole('link', { name: 'Ana Souza' })
    await expect(first).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, first, page.getByRole('button', { name: 'Novo interessado' }), page.getByLabel('Status'), page.getByLabel('Buscar por nome ou WhatsApp'), page.getByRole('button', { name: 'Chamar no WhatsApp' }).first())
    // A card, not a table row: the header row is for screen readers only and each Interessado is a block.
    const card = page.locator('tbody tr').first()
    expect(await card.evaluate((row) => getComputedStyle(row).display)).not.toBe('table-row')
    await expect(card).toContainText('(92) 99123-4567')
    await expect(card).toContainText('Formulário do anúncio Banco Scrambler')
    await expect(card.locator('td[data-label="Última atividade"]')).toBeVisible()
  })

  test('Hoje\'s "Ver" opens the list on the new ones', async ({ page }) => {
    await mockInteressados(page)
    await page.goto('/hoje')

    const entry = page.getByRole('link', { name: /1 novo interessado esperando contato/ })
    await expectThumbSized(48, entry)
    await entry.click()

    await expect(page.getByLabel('Status')).toHaveValue('new')
    await expect(page.locator('tbody tr')).toHaveCount(1)
    await expectNoSideScroll(page)
  })

  test('"Novo interessado" is a sheet with its buttons at the bottom, and the taken WhatsApp is a thumb-sized way to the other one', async ({ page }) => {
    await mockInteressados(page)
    await page.goto('/interessados')
    await page.getByRole('button', { name: 'Novo interessado' }).click()

    const sheet = await expectSheetFits(page, 'Novo interessado', ['Salvar', 'Cancelar'])
    await expectThumbSized(48, sheet.getByLabel('Nome'), sheet.getByLabel('WhatsApp'), sheet.getByLabel('E-mail'), sheet.getByLabel('Observação'), sheet.getByRole('button', { name: 'Salvar' }), sheet.getByRole('button', { name: 'Cancelar' }))
    await sheet.getByLabel('Nome').fill('Diego Alves')
    await sheet.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await sheet.getByRole('button', { name: 'Salvar' }).click()
    await expect(sheet.getByText('Já existe um interessado com este WhatsApp.')).toBeVisible()
    await expectSheetFits(page, 'Novo interessado', ['Salvar', 'Cancelar'])
    const open = sheet.getByRole('button', { name: 'Abrir interessado' })
    await expectThumbSized(48, open)
    await open.click()

    await expect(page.getByRole('heading', { name: 'Ana Souza', level: 1 })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the Interessado\'s page: actions a thumb can hit, and every sheet fits the screen', async ({ page }) => {
    await mockInteressados(page)
    await page.goto(`/interessados/${leadIds.ana}`)

    await expect(page.getByRole('heading', { name: 'Ana Souza', level: 1 })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Chamar no WhatsApp' }), page.getByRole('button', { name: 'Criar pedido' }), page.getByRole('button', { name: 'Mudar status' }), page.getByRole('button', { name: 'Mais ações' }))

    await page.getByRole('button', { name: 'Mais ações' }).click()
    const items = page.locator('.enc-action-menu__panel button')
    await expect(items).toHaveCount(3)
    await expectThumbSized(48, ...(await items.all()))
    await page.getByRole('button', { name: 'Corrigir dados' }).click()
    const edit = await expectSheetFits(page, 'Corrigir dados', ['Salvar', 'Cancelar'])
    await expectThumbSized(48, edit.getByLabel('Nome'), edit.getByLabel('E-mail'))
    await edit.getByRole('button', { name: 'Cancelar' }).click()

    await page.getByRole('button', { name: 'Mais ações' }).click()
    await page.getByRole('button', { name: 'Adicionar observação' }).click()
    const note = await expectSheetFits(page, 'Adicionar observação', ['Adicionar', 'Cancelar'])
    await expectThumbSized(48, note.getByLabel('Observação'))
    await note.getByRole('button', { name: 'Cancelar' }).click()

    await page.getByRole('button', { name: 'Mais ações' }).click()
    await page.getByRole('button', { name: 'Apagar dados' }).click()
    await expectSheetFits(page, 'Apagar os dados de Ana Souza?', ['Apagar dados', 'Voltar'])
    await page.getByRole('dialog').getByRole('button', { name: 'Voltar' }).click()

    await page.getByRole('button', { name: 'Mudar status' }).click()
    await page.getByRole('button', { name: 'Virou pedido' }).click()
    await expectSheetFits(page, 'Marcar como Virou pedido?', ['Marcar', 'Voltar'])
    await page.getByRole('dialog').getByRole('button', { name: 'Voltar' }).click()
  })

  test('"Chamar no WhatsApp", then "Já falou com a pessoa?": the answer is a thumb-sized button', async ({ page }) => {
    await mockInteressados(page)
    await page.addInitScript(() => {
      window.open = () => null
    })
    await page.goto(`/interessados/${leadIds.ana}`)

    await page.getByRole('button', { name: 'Chamar no WhatsApp' }).click()
    const mark = page.getByRole('button', { name: 'Marcar como Em conversa' })
    await expect(mark).toBeVisible()
    await expectThumbSized(48, mark)
    await expectNoSideScroll(page)
  })

  test('"Criar pedido" opens Novo pedido with the name and WhatsApp typed, and nothing scrolls sideways', async ({ page }) => {
    await mockInteressados(page)
    await page.goto(`/interessados/${leadIds.ana}`)
    await page.getByRole('button', { name: 'Criar pedido' }).click()

    await expect(page.getByText('Pedido para o interessado Ana Souza. Ao salvar, ele passa para Virou pedido.')).toBeVisible()
    await expect(page.getByLabel('Nome', { exact: true })).toHaveValue('Ana Souza')
    await expect(page.getByLabel('WhatsApp')).toHaveValue('(92) 99123-4567')
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Nome', { exact: true }), page.getByLabel('WhatsApp'), page.getByRole('button', { name: 'Criar cliente' }))
  })

  test('the erased page is readable and has no action', async ({ page }) => {
    await mockInteressados(page)
    await page.goto(`/interessados/${leadIds.ana}`)
    await page.getByRole('button', { name: 'Mais ações' }).click()
    await page.getByRole('button', { name: 'Apagar dados' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Apagar dados' }).click()

    await expect(page.getByRole('heading', { name: 'Interessado apagado', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Chamar no WhatsApp' })).toHaveCount(0)
    await expectNoSideScroll(page)
  })
})
