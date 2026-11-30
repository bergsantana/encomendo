import { expect, test } from '@playwright/test'

import { runContaFlow } from './m8-conta-flow'
import { mailpitUrl } from './support'

// Minha conta against the real stack at desktop width (see admin.spec.ts for
// how to run it, and m8-conta-flow.ts for the flow): the member's own data,
// the "Avisos por e-mail" switch (on for the Dono, off for a new Admin), what
// a reload keeps, and the notice a store page order sends only to the members
// who turned it on. It needs the worker, which runs the outbox relay. The
// phone twin is phone-conta.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Minha conta against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(240_000)

  test('the switch is on for the Dono, off for a new Admin, kept across a reload, and decides who gets the store order email', async ({ page, request, browser }) => {
    await runContaFlow(page, request, browser, { phone: false })
  })
})
