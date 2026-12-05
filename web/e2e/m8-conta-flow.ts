import { expect, type APIRequestContext, type Browser, type Page } from '@playwright/test'

import { payCheckout } from './m10-payments-support'
import { joinTeam, placeStoreOrder, publishStore } from './m8-support'
import { expectNoSideScroll, expectThumbSized, latestEmail, mailpitUrl, openMenu, unique } from './support'

// The milestone 8 "Minha conta" flow, shared by conta.spec.ts (desktop) and
// phone-conta.spec.ts (390 x 844): the member's own data, the "Avisos por
// e-mail" switch (on for the Dono, off for a new Admin), what a reload keeps,
// and the email the switch decides: a store page order mails the members who
// turned it on and nobody else (ADR 0034).

/** relayWait outlasts one tick (30 s) of the worker's outbox relay, which sends the staff notice. */
const relayWait = 70_000
const switchName = 'Avisar quando chegar um pedido pela página da loja'

/** ContaFlow says how the flow checks the size: at phone width it also looks for sideways scroll and 48 px targets. */
export interface ContaFlow {
  phone: boolean
}

/** openAccount opens Minha conta from the menu, the way a member finds it. */
async function openAccount(page: Page): Promise<void> {
  await openMenu(page)
  await page.getByRole('navigation', { name: 'Menu principal' }).getByRole('link', { name: 'Minha conta', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Minha conta' })).toBeVisible()
}

/** mailTexts is the text of every message Mailpit holds for `to`. */
async function mailTexts(request: APIRequestContext, to: string): Promise<string[]> {
  const found = await request.get(`${mailpitUrl}/api/v1/search`, { params: { query: `to:${to}` } })
  expect(found.ok(), `Mailpit at ${mailpitUrl} answered ${found.status()}`).toBe(true)
  const messages = ((await found.json()) as { messages?: { ID: string }[] }).messages ?? []
  const texts: string[] = []
  for (const { ID } of messages) {
    const message = await request.get(`${mailpitUrl}/api/v1/message/${ID}`)
    expect(message.ok(), `Mailpit at ${mailpitUrl} answered ${message.status()}`).toBe(true)
    texts.push(((await message.json()) as { Text: string }).Text)
  }
  return texts
}

/**
 * runContaFlow runs the whole flow on `page`, the Dono's admin at the size
 * under test. The Admin joins in a browser of the same size.
 */
export async function runContaFlow(page: Page, request: APIRequestContext, browser: Browser, { phone }: ContaFlow): Promise<void> {
  const store = await publishStore(page, request, phone ? 'fonecontav' : 'conta')
  const owner = { name: 'Elisa Prado', email: store.owner.email }
  const admin = await joinTeam(browser, request, store.api, { name: 'Davi Rocha', email: unique('admin').email, role: 'admin' })
  try {
    // The Dono: their own data, and the switch on by default.
    await openAccount(page)
    await expect(page.getByRole('main').getByText('Nome', { exact: true })).toBeVisible()
    await expect(page.getByRole('main').getByText(owner.name, { exact: true })).toBeVisible()
    await expect(page.getByRole('main').getByText(owner.email, { exact: true })).toBeVisible()
    await expect(page.getByText('Loja: Oficina Conta')).toBeVisible()
    await expect(page.getByText('Papel: Dono')).toBeVisible()
    await expect(page.getByText('Avisos por e-mail', { exact: true })).toBeVisible()
    await expect(page.getByText('Vale só para esta loja.')).toBeVisible()
    const toggle = page.getByRole('switch', { name: switchName })
    await expect(toggle).toBeChecked()
    if (phone) {
      await expectNoSideScroll(page)
      await expectThumbSized(48, toggle)
    }

    // It saves at once and a reload keeps it, both ways.
    await toggle.click()
    await expect(page.getByText('Aviso desligado.')).toBeVisible()
    await page.reload()
    await expect(page.getByRole('heading', { name: 'Minha conta' })).toBeVisible()
    await expect(page.getByRole('switch', { name: switchName })).not.toBeChecked()
    await page.getByRole('switch', { name: switchName }).click()
    await expect(page.getByText('Aviso ligado.')).toBeVisible()
    await page.reload()
    await expect(page.getByRole('switch', { name: switchName })).toBeChecked()

    // The new Admin: their own data, the switch off.
    await openAccount(admin.page)
    await expect(admin.page.getByRole('main').getByText('Davi Rocha', { exact: true })).toBeVisible()
    await expect(admin.page.getByRole('main').getByText(admin.email, { exact: true })).toBeVisible()
    await expect(admin.page.getByText('Loja: Oficina Conta')).toBeVisible()
    await expect(admin.page.getByText('Papel: Admin')).toBeVisible()
    const adminToggle = admin.page.getByRole('switch', { name: switchName })
    await expect(adminToggle).not.toBeChecked()
    if (phone) await expectNoSideScroll(admin.page)

    // A store page order mails the Dono and not the Admin, who has the notice off. The invitation is the Admin's only email so far.
    const shop = await page.context().newPage()
    // The notice goes out once the order is paid, through Asaas (ADR 0046, ADR 0048): the client pays each order right after making it.
    const first = await placeStoreOrder(shop, store.owner.slug, { name: 'Rafael Lima', phone: '(92) 99123-4567' })
    await payCheckout(shop, request)
    const notice = await latestEmail(request, owner.email, 1, relayWait)
    expect(notice).toContain(`recebeu o pedido ${first.number} pela página da loja`)
    expect(notice, 'the notice never names the client').not.toMatch(/Rafael|Lima|99123|4567/)

    // The Admin turns it on, it is still on after a reload, and the next order mails them too.
    await adminToggle.click()
    await expect(admin.page.getByText('Aviso ligado.')).toBeVisible()
    await admin.page.reload()
    await expect(admin.page.getByRole('switch', { name: switchName })).toBeChecked()
    const second = await placeStoreOrder(shop, store.owner.slug, { name: 'Rafael Lima', phone: '(92) 99123-4567' })
    await payCheckout(shop, request)
    expect(second.number).not.toBe(first.number)
    const adminNotice = await latestEmail(request, admin.email, 2, relayWait)
    expect(adminNotice).toContain(`recebeu o pedido ${second.number} pela página da loja`)
    // Order 1 was relayed ticks ago, before the Admin turned the switch on: the Admin's mail is the invitation and this notice, and no word of order 1.
    const adminMail = await mailTexts(request, admin.email)
    expect(adminMail, 'the Admin\'s emails: the invitation and one notice').toHaveLength(2)
    expect(adminMail.join('\n'), 'a notice for the order made while the switch was off').not.toContain(first.number)
    await shop.close()
  } finally {
    await admin.context.close()
  }
}
