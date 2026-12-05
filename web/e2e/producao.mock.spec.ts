import { expect, test } from '@playwright/test'

import { mockProducao } from './producao-mock'
import { openMenu } from './support'

// Produção at desktop size, against `vite preview` with the API mocked
// (e2e/producao-mock.ts, written from docs/api/openapi.yaml), so this spec runs
// in CI with no stack; producao.spec.ts runs the flow against the real stack.
// The phone sizes are in phone-producao.mock.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

const mesa = 'Mesa de jantar com um nome bem comprido de proposito'

test.describe('Produção with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs (producao.spec.ts, phone-estoque-producao.spec.ts)')

  test('the Dono finds Produção in the menu and reads the board, every column side by side', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Produção', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Produção', exact: true })).toBeVisible()
    for (const title of ['Na fila', 'Corte', 'Acabamento', 'Pronto']) await expect(page.getByRole('heading', { name: new RegExp(`^${title}`) })).toBeVisible()
    // The column tabs are for the phone.
    await expect(page.getByRole('tablist', { name: 'Colunas do quadro' })).toBeHidden()
    await expect(page.getByText('Os trabalhos entram na fila quando o cliente paga o sinal.')).toBeVisible()

    const card = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(card.getByText('Cor: Nogueira · Tampo: Vidro temperado')).toBeVisible()
    await expect(card.getByRole('link', { name: 'Pedido P-0231' })).toBeVisible()
    await expect(card.getByText('Precisa chegar até 10/12/2026')).toBeVisible()
    await expect(card.getByText('Previsto: 08/12/2026')).toBeVisible()
    await expect(card.getByText('Sem responsável')).toBeVisible()
    // The alerts are icon and word.
    await expect(card.getByText('Pode atrasar')).toBeVisible()
    await expect(page.getByRole('article', { name: '1× Estante' }).getByText('Atrasada')).toBeVisible()
  })

  test('the board uses the admin sizes on a desktop: 14 px text, 38 px controls, a 38 px main move', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')

    const card = page.getByRole('article', { name: `2× ${mesa}` })
    await expect(card.getByText('Sem responsável')).toBeVisible()
    await expect(page.locator('section.producao')).toHaveClass(/enc-workshop/)
    for (const control of [card.getByRole('button', { name: /^Iniciar/ }), card.getByRole('button', { name: /^Escolher responsável/ }), page.getByRole('tab', { name: 'Quadro' })]) {
      const height = await control.evaluate((node) => node.getBoundingClientRect().height)
      expect(height, 'control height in px').toBeLessThanOrEqual(40)
    }
    for (const text of [card.getByText('Previsto: 08/12/2026'), card.getByText('Precisa chegar até 10/12/2026')]) {
      const px = await text.evaluate((node) => Number.parseFloat(getComputedStyle(node).fontSize))
      expect(px, 'text size in px').toBe(14)
    }
    await expect(page.getByRole('heading', { level: 1 })).toHaveCSS('font-size', '32px')
  })

  test('"Iniciar" moves a job to the first stage and says so', async ({ page }) => {
    const mock = await mockProducao(page, 'owner')
    await page.goto('/producao')

    await page.getByRole('button', { name: 'Iniciar', exact: false }).first().click()

    await expect(page.getByRole('status')).toHaveText(`${mesa} em Corte.`)
    expect(mock.moves).toEqual([{ route: 'start', id: mock.jobs[0]?.orderItemId, body: { version: 0 } }])
    const corte = page.locator('section.column', { has: page.getByRole('heading', { name: /^Corte/ }) })
    await expect(corte.getByRole('article')).toHaveCount(2)
  })

  test('"Mover para" and "Voltar para" follow the stages, and "Voltar para Na fila" leaves the first one', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')
    const cadeira = page.getByRole('article', { name: '1× Cadeira' })

    await cadeira.getByRole('button', { name: /^Mover para Acabamento/ }).click()
    await expect(page.getByRole('status')).toHaveText('Cadeira em Acabamento.')
    await cadeira.getByRole('button', { name: /^Voltar para Corte/ }).click()
    await expect(page.getByRole('status')).toHaveText('Cadeira voltou para Corte.')
    await cadeira.getByRole('button', { name: /^Voltar para Na fila/ }).click()
    await expect(page.getByRole('status')).toHaveText('Cadeira voltou para Na fila.')
  })

  test('"Tudo certo" at the last stage sends the job to Pronto', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')

    await page.getByRole('article', { name: '1× Estante' }).getByRole('button', { name: /^Tudo certo/ }).click()

    await expect(page.getByRole('status')).toHaveText('Estante pronto.')
    const pronto = page.locator('section.column', { has: page.getByRole('heading', { name: /^Pronto/ }) })
    await expect(pronto.getByRole('article')).toHaveCount(2)
  })

  test('"Com defeito" asks "O que houve?" and sends the job back to the first stage', async ({ page }) => {
    const mock = await mockProducao(page, 'owner')
    await page.goto('/producao')
    await page.getByRole('article', { name: '1× Estante' }).getByRole('button', { name: /^Com defeito/ }).click()

    const sheet = page.getByRole('dialog', { name: 'Com defeito' })
    await sheet.getByRole('button', { name: 'Voltar para Corte' }).click()
    await expect(sheet.getByText('Conte o que houve com Estante.')).toBeVisible()
    expect(mock.moves).toEqual([])

    await sheet.getByLabel('O que houve?').fill('Rachou na lixa')
    await sheet.getByRole('button', { name: 'Voltar para Corte' }).click()

    await expect(sheet).toBeHidden()
    await expect(page.getByRole('status')).toHaveText('Estante voltou para Corte.')
    expect(mock.moves).toEqual([{ route: 'finish', id: mock.jobs[2]?.orderItemId, body: { check: 'defective', note: 'Rachou na lixa', version: 2 } }])
  })

  test('the Dono chooses the responsável from the team, and takes them away', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')
    const card = page.getByRole('article', { name: `2× ${mesa}` })

    await card.getByRole('button', { name: /^Escolher responsável/ }).click()
    const sheet = page.getByRole('dialog', { name: 'Escolher responsável' })
    await sheet.getByRole('button', { name: /Bruno Lima/ }).click()

    await expect(sheet).toBeHidden()
    await expect(page.getByRole('status')).toHaveText(`Bruno Lima é o responsável por ${mesa}.`)
    await expect(card.getByText('Responsável: Bruno Lima')).toBeVisible()

    await card.getByRole('button', { name: /^Tirar responsável/ }).click()
    await expect(card.getByText('Sem responsável')).toBeVisible()
  })

  test('a Funcionário takes and drops jobs, and cannot choose anyone', async ({ page }) => {
    await mockProducao(page, 'staff')
    await page.goto('/producao')
    const card = page.getByRole('article', { name: `2× ${mesa}` })

    await expect(card.getByRole('button', { name: /^Escolher responsável/ })).toHaveCount(0)
    await card.getByRole('button', { name: /^Pegar/ }).click()
    await expect(page.getByRole('status')).toHaveText(`Você pegou ${mesa}.`)
    await expect(card.getByText('Responsável: Ana Souza')).toBeVisible()
    await card.getByRole('button', { name: /^Largar/ }).click()
    await expect(page.getByRole('status')).toHaveText(`Você largou ${mesa}.`)
  })

  test('"Minhas" keeps only the caller\'s jobs', async ({ page }) => {
    await mockProducao(page, 'staff')
    await page.goto('/producao')
    await expect(page.getByRole('article')).toHaveCount(4)

    await page.getByLabel('Minhas', { exact: true }).check()
    await expect(page.getByRole('article')).toHaveCount(1)
    await expect(page.getByRole('article', { name: '1× Cadeira' })).toBeVisible()

    await page.getByLabel('Todos', { exact: true }).check()
    await expect(page.getByRole('article')).toHaveCount(4)
  })

  test('a Visualizador reads the board and has no action', async ({ page }) => {
    await mockProducao(page, 'viewer')
    await page.goto('/producao')

    await expect(page.getByRole('article')).toHaveCount(4)
    await expect(page.getByRole('article').getByRole('button')).toHaveCount(0)
    await expect(page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Produção', exact: true })).toBeVisible()
  })

  test('Quadro shows this week\'s capacity above the board and leads to Semanas', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')

    const panel = page.locator('section.capacity')
    await expect(panel.getByRole('heading', { name: 'Capacidade desta semana' })).toBeVisible()
    await expect(panel.getByText('12 de 40 unidades')).toBeVisible()
    await expect(page.getByRole('article', { name: `2× ${mesa}` })).toBeVisible()
    await panel.getByRole('button', { name: 'Ver as próximas semanas' }).click()
    await expect(page).toHaveURL(/tab=semanas/)
    await expect(page.locator('section.week')).toHaveCount(6)
  })

  test('Semanas lists six weeks, this one first, with the capacity or the missing limit', async ({ page }) => {
    await mockProducao(page, 'owner')
    await page.goto('/producao')
    await page.getByRole('tab', { name: 'Semanas' }).click()

    await expect(page.getByRole('heading', { name: 'Semana de 30/11/2026 a 06/12/2026' })).toBeVisible()
    await expect(page.locator('section.week')).toHaveCount(6)
    await expect(page.getByText('Esta semana', { exact: true })).toHaveCount(1)
    await expect(page.getByText('12 de 40 unidades')).toBeVisible()
    await expect(page.getByText(`12× ${mesa} · P-0231`)).toBeVisible()
  })

  test('Semanas without a capacity links the Dono to Configurações', async ({ page }) => {
    await mockProducao(page, 'owner', { capacity: null })
    await page.goto('/producao?tab=semanas')

    await expect(page.getByText('Sem limite por semana. Defina a capacidade em')).toBeVisible()
    await page.getByRole('link', { name: 'Configurações', exact: true }).last().click()
    await expect(page).toHaveURL(/\/configuracoes$/)
  })

  test('Configurações edits the capacity and the stages, and saves them in two calls', async ({ page }) => {
    const mock = await mockProducao(page, 'owner')
    await page.goto('/configuracoes')

    const capacity = page.getByLabel('Capacidade por semana')
    await expect(capacity).toHaveValue('40')
    await capacity.fill('60')
    const stages = page.getByRole('group', { name: 'Etapas da produção' })
    await stages.getByLabel('Etapa 2', { exact: true }).fill('Pintura')
    await stages.getByRole('button', { name: 'Subir etapa 2' }).click()
    await stages.getByRole('button', { name: 'Nova etapa' }).click()
    await stages.getByLabel('Etapa 3', { exact: true }).fill('Embalagem')
    await page.getByRole('button', { name: 'Salvar', exact: true }).click()

    await expect(page.getByRole('status')).toHaveText('Configurações salvas.')
    expect(mock.settingsSaves).toMatchObject([{ weeklyCapacity: 60, productionEnabled: true }])
    expect(mock.stageSaves).toMatchObject([{ version: 2, stages: [{ name: 'Pintura' }, { name: 'Corte' }, { name: 'Embalagem' }] }])
  })

  test('Configurações refuses an empty or repeated stage name, and a capacity out of range', async ({ page }) => {
    const mock = await mockProducao(page, 'owner')
    await page.goto('/configuracoes')
    const stages = page.getByRole('group', { name: 'Etapas da produção' })

    await stages.getByLabel('Etapa 1', { exact: true }).fill('')
    await stages.getByLabel('Etapa 2', { exact: true }).fill('Acabamento')
    await stages.getByRole('button', { name: 'Nova etapa' }).click()
    await stages.getByLabel('Etapa 3', { exact: true }).fill('acabamento')
    await page.getByLabel('Capacidade por semana').fill('0')
    await page.getByRole('button', { name: 'Salvar', exact: true }).click()

    await expect(stages.getByText('Informe o nome da etapa.')).toBeVisible()
    await expect(stages.getByText('Já existe uma etapa com este nome.')).toBeVisible()
    await expect(page.getByText('Use de 1 a 100000 unidades.')).toBeVisible()
    expect(mock.settingsSaves).toEqual([])
    expect(mock.stageSaves).toEqual([])
  })
})
