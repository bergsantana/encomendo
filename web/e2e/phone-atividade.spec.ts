import { expect, test } from '@playwright/test'

import { joinTeam, seedActivityStore } from './m8-support'
import { expectNoSideScroll, expectSheetFits, expectThumbSized, mailpitUrl, openMenu } from './support'

// Atividade da loja at phone size (ADR 0029), against the real stack, in the
// `phone` project of playwright.config.ts: 390 x 844 with touch. The data is
// the same real writes as atividade.spec.ts. The drawer leads to the screen,
// every entry is a card that fits the width, "Ver alterações" opens its
// lines without pushing the page sideways, and the filters live in the
// full-screen "Filtros" sheet.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Atividade at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('the Dono finds Atividade in the drawer, opens an entry and filters in the sheet, with nothing cut off', async ({ page, request }) => {
    const store = await seedActivityStore(page, request)

    await openMenu(page)
    await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Atividade', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
    await expect(page.getByRole('navigation', { name: 'Menu principal' })).toBeHidden()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeVisible()
    // The filters are behind "Filtrar", not on the page.
    await expect(page.getByLabel('Área')).toBeHidden()
    await expectNoSideScroll(page)
    await expectThumbSized(48, page.getByRole('button', { name: 'Filtrar', exact: true }), page.getByRole('button', { name: 'Ver alterações' }).first())

    // An entry's detail: one line per field, the Dono's cost included, all inside the screen.
    const changed = page.getByRole('listitem').filter({ hasText: `Elisa Prado alterou o item ${store.item.name}` })
    await expect(changed).toHaveCount(2)
    for (const entry of await changed.all()) {
      await entry.getByRole('button', { name: 'Ver alterações' }).click()
      await entry.scrollIntoViewIfNeeded()
      const box = await entry.boundingBox()
      expect(box?.x ?? -1, 'the card starts inside the screen').toBeGreaterThanOrEqual(0)
      expect((box?.x ?? 0) + (box?.width ?? 0), 'the card ends inside the screen').toBeLessThanOrEqual(390)
    }
    await expect(changed.getByText(/Preço: R\$\s450,00 → R\$\s490,00/)).toBeVisible()
    await expect(changed.getByText(/Fornecedor principal: Custo: R\$\s300,00/)).toBeVisible()
    await expectNoSideScroll(page)

    // The sheet: Área narrows the real log; "Ver resultados" applies it and the button counts it.
    await page.getByRole('button', { name: 'Filtrar', exact: true }).click()
    const sheet = await expectSheetFits(page, 'Filtros', ['Ver resultados', 'Fechar'])
    await expectThumbSized(48, sheet.getByLabel('Área'), sheet.getByLabel('Pessoa'), sheet.getByLabel('De', { exact: true }), sheet.getByLabel('Até', { exact: true }), sheet.getByRole('button', { name: 'Limpar filtros' }), sheet.getByRole('button', { name: 'Ver resultados' }), sheet.getByRole('button', { name: 'Fechar' }))
    await sheet.getByLabel('Área').selectOption({ label: 'Pedidos' })
    await sheet.getByRole('button', { name: 'Ver resultados' }).click()
    await expect(sheet).toBeHidden()
    await expect(page.getByRole('button', { name: 'Filtrar (1)' })).toBeVisible()
    await expect(page.getByText(`Elisa Prado criou o pedido ${store.orderNumber}`)).toBeVisible()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeHidden()
    await expectNoSideScroll(page)

    // "Fechar" leaves the sheet as it was.
    await page.getByRole('button', { name: 'Filtrar (1)' }).click()
    const again = await expectSheetFits(page, 'Filtros', ['Ver resultados', 'Fechar'])
    await again.getByRole('button', { name: 'Limpar filtros' }).click()
    await again.getByRole('button', { name: 'Fechar' }).click()
    await expect(again).toBeHidden()
    await expect(page.getByText(`Elisa Prado criou o item ${store.item.name}`)).toBeHidden()
  })

  test('an Admin on a phone reads the cards without a cost field', async ({ page, request, browser }) => {
    const store = await seedActivityStore(page, request)
    const admin = await joinTeam(browser, request, store.api, { name: 'Davi Rocha', email: `admin-${store.owner.slug}@e2e.test`, role: 'admin' })
    try {
      await admin.page.goto('/atividade')
      await expect(admin.page.getByRole('heading', { name: 'Atividade da loja' })).toBeVisible()
      await expect(admin.page.getByText(`Elisa Prado alterou o item ${store.item.name}`).first()).toBeVisible()
      for (const entry of await admin.page.getByRole('button', { name: 'Ver alterações' }).all()) await entry.click()
      await expect(admin.page.getByText(/Prazo do fornecedor \(dias\): 5/).first()).toBeVisible()
      await expect(admin.page.getByText(/Custo|Preço pago/)).toHaveCount(0)
      await expectNoSideScroll(admin.page)
    } finally {
      await admin.context.close()
    }
  })
})
