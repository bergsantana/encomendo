import { expect, test } from '@playwright/test'

import { leadIds, mockInteressados } from './interessados-mock'
import { watchWhatsapp } from './support'

// Interessados at desktop size (ADR 0043, phase 3): the list, the Interessado's
// page with its actions and "Criar pedido". Against `vite preview` with the API
// mocked (e2e/interessados-mock.ts, written from docs/api/openapi.yaml), so this
// spec runs in CI with no stack. The phone sizes are in phone-interessados.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Interessados with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the list shows each Interessado with its status and origin, filters, searches and calls on WhatsApp', async ({ page }) => {
    const watch = await watchWhatsapp(page)
    await mockInteressados(page)
    await page.goto('/interessados')

    await expect(page.getByRole('heading', { name: 'Interessados', level: 1 })).toBeVisible()
    const rows = page.getByRole('table', { name: 'Interessados da loja' }).getByRole('row')
    await expect(rows).toHaveCount(4)
    await expect(rows.nth(1)).toContainText('Ana Souza')
    await expect(rows.nth(1)).toContainText('(92) 99123-4567')
    await expect(rows.nth(1)).toContainText('Novo')
    await expect(rows.nth(1)).toContainText('Formulário do anúncio Banco Scrambler')
    await expect(rows.nth(2)).toContainText('Cadastrado pela equipe')
    await expect(rows.nth(3)).toContainText('Formulário da Meta')

    await rows.nth(1).getByRole('button', { name: 'Chamar no WhatsApp' }).click()
    expect((await watch.opened())[0]).toMatch(/^https:\/\/wa\.me\/5592991234567\?text=/)

    await page.getByLabel('Status').selectOption('lost')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(1)).toContainText('Carla Dias')
    await page.getByLabel('Status').selectOption('')
    await page.getByLabel('Buscar por nome ou WhatsApp').fill('bruno')
    await page.getByLabel('Buscar por nome ou WhatsApp').press('Enter')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(1)).toContainText('Bruno Lima')
  })

  test('"Novo interessado" adds one, and a WhatsApp already in the store opens the one who has it', async ({ page }) => {
    const mock = await mockInteressados(page)
    await page.goto('/interessados')

    await page.getByRole('button', { name: 'Novo interessado' }).click()
    const drawer = page.getByRole('dialog', { name: 'Novo interessado' })
    await drawer.getByLabel('Nome').fill('Diego Alves')
    await drawer.getByLabel('WhatsApp').fill('(92) 99123-4567')
    await drawer.getByRole('button', { name: 'Salvar' }).click()
    await expect(drawer.getByText('Já existe um interessado com este WhatsApp.')).toBeVisible()
    await drawer.getByRole('button', { name: 'Abrir interessado' }).click()
    await expect(page.getByRole('heading', { name: 'Ana Souza', level: 1 })).toBeVisible()

    await page.goto('/interessados')
    await page.getByRole('button', { name: 'Novo interessado' }).click()
    const again = page.getByRole('dialog', { name: 'Novo interessado' })
    await again.getByLabel('Nome').fill('Diego Alves')
    await again.getByLabel('WhatsApp').fill('(92) 98000-1111')
    await again.getByLabel('Observação').fill('Veio pelo direct do Instagram.')
    await again.getByRole('button', { name: 'Salvar' }).click()

    await expect(page.getByRole('heading', { name: 'Diego Alves', level: 1 })).toBeVisible()
    await expect(page.getByText('Interessado cadastrado.')).toBeVisible()
    await expect(page.getByText('Cadastrado pela equipe').first()).toBeVisible()
    expect(mock.creates.at(-1)).toMatchObject({ name: 'Diego Alves', phone: '(92) 98000-1111', note: 'Veio pelo direct do Instagram.' })
  })

  test('the Interessado\'s page: calls, then offers "Em conversa", takes a note and moves the status', async ({ page }) => {
    const mock = await mockInteressados(page)
    const watch = await watchWhatsapp(page)
    await page.goto('/interessados')
    await page.getByRole('link', { name: 'Ana Souza' }).click()

    await expect(page.getByRole('heading', { name: 'Ana Souza', level: 1 })).toBeVisible()
    await expect(page.getByText('Preencheu o formulário do anúncio Banco Scrambler')).toBeVisible()
    await expect(page.getByText('Qual a sua moto?: Scrambler 400')).toBeVisible()
    await expect(page.getByText('Quer receber novidades pelo WhatsApp: Sim')).toBeVisible()
    await expect(page.getByText('Sem pedido, os dados são apagados em 04/12/2027.')).toBeVisible()

    await page.getByRole('button', { name: 'Chamar no WhatsApp' }).click()
    expect((await watch.opened())[0]).toMatch(/^https:\/\/wa\.me\/5592991234567/)
    await expect(page.getByText('Já falou com a pessoa?')).toBeVisible()
    expect(mock.moves).toEqual([])
    await page.getByRole('button', { name: 'Marcar como Em conversa' }).click()
    await expect(page.getByText('Status alterado.')).toBeVisible()
    await expect(page.getByText('Ana Souza mudou para Em conversa')).toBeVisible()
    expect(mock.moves).toEqual([{ status: 'talking', version: 1 }])

    await page.getByRole('button', { name: 'Mais ações' }).click()
    await page.getByRole('button', { name: 'Adicionar observação' }).click()
    await page.getByRole('dialog', { name: 'Adicionar observação' }).getByLabel('Observação').fill('Pediu orçamento do banco.')
    await page.getByRole('button', { name: 'Adicionar', exact: true }).click()
    await expect(page.getByText('Observação adicionada.')).toBeVisible()
    await expect(page.getByText('Ana Souza: Pediu orçamento do banco.')).toBeVisible()

    await page.getByRole('button', { name: 'Mudar status' }).click()
    await page.getByRole('button', { name: 'Perdido' }).click()
    await expect(page.getByText('Status alterado.')).toBeVisible()
    await expect(page.getByText('Perdido', { exact: true }).first()).toBeVisible()
  })

  test('"Apagar dados" asks first and leaves the erased page, with no actions', async ({ page }) => {
    const mock = await mockInteressados(page)
    await page.goto(`/interessados/${leadIds.ana}`)

    await page.getByRole('button', { name: 'Mais ações' }).click()
    await page.getByRole('button', { name: 'Apagar dados' }).click()
    const sheet = page.getByRole('dialog', { name: 'Apagar os dados de Ana Souza?' })
    await expect(sheet).toContainText('Os pedidos e os clientes não mudam.')
    await sheet.getByRole('button', { name: 'Apagar dados' }).click()

    await expect(page.getByRole('heading', { name: 'Interessado apagado', level: 1 })).toBeVisible()
    await expect(page.getByText('Dados apagados.')).toBeVisible()
    await expect(page.getByText('Os dados deste interessado foram apagados em 10/12/2026.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Chamar no WhatsApp' })).toHaveCount(0)
    await expect(page.getByText('Ana Souza', { exact: true })).toHaveCount(1) // only the member's own name in the menu
    expect(mock.erased).toBe(1)
  })

  test('"Criar pedido" opens Novo pedido with the name and WhatsApp, asks the CPF there, and the Interessado becomes "Virou pedido"', async ({ page }) => {
    const mock = await mockInteressados(page)
    await page.goto('/interessados')
    await page.getByRole('link', { name: 'Ana Souza' }).click()
    await page.getByRole('button', { name: 'Criar pedido' }).click()

    await expect(page.getByRole('heading', { name: 'Novo pedido', level: 1 })).toBeVisible()
    await expect(page.getByText('Pedido para o interessado Ana Souza. Ao salvar, ele passa para Virou pedido.')).toBeVisible()
    await expect(page.getByLabel('Nome', { exact: true })).toHaveValue('Ana Souza')
    await expect(page.getByLabel('WhatsApp')).toHaveValue('(92) 99123-4567')
    const pair = page.getByRole('group', { name: 'CPF ou CNPJ' })
    await pair.getByRole('radio', { name: 'CPF', exact: true }).check()
    await pair.getByRole('textbox', { name: 'CPF', exact: true }).fill('52998224725')
    await page.getByRole('button', { name: 'Criar cliente' }).click()
    await page.getByRole('button', { name: 'Adicionar item' }).click()
    await page.getByRole('dialog').getByRole('button', { name: /Farol LED/ }).click()
    await page.getByRole('button', { name: 'Salvar rascunho' }).click()
    await expect(page.getByText('Pedido P-0231 criado.')).toBeVisible()

    expect(mock.orders.at(-1)).toMatchObject({ leadId: leadIds.ana, newCustomer: { name: 'Ana Souza', phone: '5592991234567', document: { kind: 'cpf', value: '52998224725' } } })

    await page.goto(`/interessados/${leadIds.ana}`)
    await expect(page.getByRole('link', { name: 'Virou pedido P-0231' }).first()).toBeVisible()
    await expect(page.getByRole('button', { name: 'Criar pedido' })).toHaveCount(0)
  })

  test('the Visualizador reads the list and the page with no button that changes anything', async ({ page }) => {
    await mockInteressados(page, { role: 'viewer' })
    await page.goto('/interessados')

    await expect(page.getByRole('link', { name: 'Ana Souza' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Novo interessado' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Chamar no WhatsApp' })).toHaveCount(0)
    await page.getByRole('link', { name: 'Ana Souza' }).click()
    await expect(page.getByRole('heading', { name: 'Ana Souza', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Criar pedido' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Mais ações' })).toHaveCount(0)
  })
})
