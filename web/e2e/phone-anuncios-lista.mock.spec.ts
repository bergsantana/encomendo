import { expect, test } from '@playwright/test'

import { mockAnuncios } from './anuncios-lista-mock'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, openMenu } from './support'

// Anúncios at phone size (ADR 0029, 0043), in the `phone` project of
// playwright.config.ts: 390 x 844, touch. Like anuncios-lista.mock.spec.ts it runs
// against `vite preview` with the API mocked (e2e/anuncios-lista-mock.ts).
// Nothing may scroll sideways, every control a thumb hits is 48 px tall, the
// list and the days of the results become cards, and the buttons of a step and of a
// sheet stay at the bottom of the screen.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Anúncios at phone size, with the API mocked', () => {
  test.skip(realStack, 'runs only against `vite preview`: the real stack has its own specs')

  test('the drawer leads to the list, whose ads are cards a thumb can open', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/hoje')
    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Anúncios', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Anúncios', level: 1 })).toBeVisible()
    const first = page.getByRole('link', { name: 'Banco Scrambler' })
    await expect(first).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, first, page.getByRole('button', { name: 'Novo anúncio' }), page.getByLabel('Status'))
    // A card, not a table row: the header row is for screen readers only and each ad is a block.
    const card = page.locator('tbody tr').first()
    expect(await card.evaluate((row) => getComputedStyle(row).display)).not.toBe('table-row')
    await expect(card).toContainText('R$ 25,00 por dia')
    // The caption is drawn by CSS from data-label, so the cell carries it and is shown inline in the card.
    await expect(card.locator('td[data-label="Gasto hoje"]')).toBeVisible()
    await expect(card).toContainText('1.234 cliques')
  })

  test('"Novo anúncio" is one column per step, with its buttons fixed at the bottom', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/anuncios/novo')
    const next = page.getByRole('button', { name: 'Continuar' })

    await expect(page.getByText('1 de 3')).toBeVisible()
    await expectNoSideScroll(page)
    await expect(next).toBeInViewport({ ratio: 1 })
    await expectThumbSized(48, next, page.getByRole('button', { name: 'Cancelar' }), page.getByLabel('Texto do anúncio'), page.getByLabel('Nome do anúncio'), page.getByLabel('Um item'), page.getByLabel('A página da loja'))

    await page.getByLabel('Um item').check()
    await page.getByRole('button', { name: 'Buscar item' }).click()
    const sheet = await expectSheetFits(page, 'Buscar item', ['Fechar'])
    await sheet.getByRole('button', { name: /Banco de couro Scrambler/ }).click()
    await expect(page.getByLabel('Foto 1')).toBeChecked()
    await expectThumbSized(48, page.getByLabel('Foto 1'), page.getByLabel('Foto de capa da loja'))
    await page.getByLabel('Texto do anúncio').fill('Banco de couro feito sob medida.')
    await expectNoSideScroll(page)
    // The step is long enough to scroll; the buttons stay on the screen.
    await expect(next).toBeInViewport({ ratio: 1 })
    await next.click()

    await expect(page.getByText('2 de 3')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('radio', { name: /Visitar a página/ }), page.getByRole('radio', { name: /Formulário/ }), page.getByLabel('Título (opcional)'))
    await expect(page.getByRole('button', { name: 'Continuar' })).toBeInViewport({ ratio: 1 })
    await page.getByRole('button', { name: 'Continuar' }).click()

    await expect(page.getByText('3 de 3')).toBeVisible()
    await expect(page.getByText('Mínimo da Meta: R$ 6,00 por dia.')).toBeVisible()
    await page.getByLabel('Orçamento por dia (R$)').fill('25,00')
    await page.getByLabel('Sem data para terminar').uncheck()
    await page.getByLabel('Começa em').fill('2026-12-10')
    await page.getByLabel('Termina em').fill('2026-12-29')
    await expect(page.getByRole('status').getByText('Até R$ 500,00 em 20 dias')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('Orçamento por dia (R$)'), page.getByLabel('Buscar cidade'), page.getByLabel('Raio (km)'), page.getByLabel('Começa em'), page.getByLabel('Termina em'), page.getByLabel('Sem data para terminar'))
    const create = page.getByRole('button', { name: 'Criar anúncio' })
    await expect(create).toBeInViewport({ ratio: 1 })
    // On a phone the review sits in the column right above the buttons that send the ad.
    const review = page.getByRole('region', { name: 'Revise antes de criar' })
    await expect(review).toContainText('Até R$ 500,00 em 20 dias')
    const [reviewBox, stepBox] = [await review.boundingBox(), await page.getByRole('region', { name: 'Orçamento, região e duração' }).boundingBox()]
    expect(stepBox === null || reviewBox === null ? 0 : reviewBox.y - stepBox.y).toBeGreaterThan(0)
    await expectThumbSized(48, create, page.getByRole('button', { name: 'Voltar' }))

    await create.click()
    await expect(page.getByText('Anúncio enviado. A Meta vai analisar antes de mostrar.')).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the city search gives answers a thumb can hit', async ({ page }) => {
    await mockAnuncios(page)
    await page.goto('/anuncios/novo')
    await page.getByLabel('A página da loja').check()
    await page.getByLabel('Texto do anúncio').fill('A nossa loja.')
    await page.getByRole('button', { name: 'Continuar' }).click()
    await page.getByRole('button', { name: 'Continuar' }).click()

    await page.getByLabel('Buscar cidade').fill('Mana')
    const answers = page.getByRole('list', { name: 'Cidades encontradas' }).getByRole('button')
    await expect(answers).toHaveCount(2)
    await expectThumbSized(48, answers.first(), answers.last())
    await answers.last().click()
    await expect(page.getByText('Manacapuru, Amazonas', { exact: true })).toBeVisible()
    await expectNoSideScroll(page)
  })

  test('the ad\'s page: days are cards, and the sheets of Encerrar and Mudar orçamento fit the screen', async ({ page }) => {
    const mock = await mockAnuncios(page)
    await page.goto(`/anuncios/${mock.ads[0]?.id}`)

    await expect(page.getByRole('heading', { name: 'Banco Scrambler', level: 1 })).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Pausar' }), page.getByRole('button', { name: 'Encerrar' }), page.getByRole('button', { name: 'Mudar orçamento' }))
    const day = page.getByRole('table', { name: 'Resultados por dia' }).locator('tbody tr').first()
    await day.scrollIntoViewIfNeeded()
    expect(await day.evaluate((row) => getComputedStyle(row).display)).not.toBe('table-row')
    await expect(day.locator('td[data-label="Gasto"]')).toBeVisible()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByLabel('De'), page.getByLabel('Até'), page.getByRole('button', { name: 'Ver período' }))

    await page.getByRole('button', { name: 'Mudar orçamento' }).click()
    await expectSheetFits(page, 'Mudar orçamento', ['Salvar', 'Cancelar'])
    await page.getByRole('button', { name: 'Cancelar' }).click()

    await page.getByRole('button', { name: 'Encerrar' }).click()
    await expectSheetFits(page, 'Encerrar o anúncio?', ['Encerrar', 'Voltar'])
  })
})
