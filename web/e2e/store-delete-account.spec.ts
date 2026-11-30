import { expect, test } from '@playwright/test'

import { runDeleteAccountFlow } from './m8-delete-flow'
import { mailpitUrl } from './support'

// "Excluir minha conta" against the real stack at desktop width (see
// admin.spec.ts for how to run it, and m8-delete-flow.ts for the flow): a
// client orders on the store page, claims the order, deletes the account and
// is signed out with the product's message. The list does not come back, and
// the tracking link still opens the order. The phone twin is
// phone-store-delete-account.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('deleting the client account against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('a client who deletes the account is signed out, loses the list, and keeps the tracking link', async ({ page, request }) => {
    await runDeleteAccountFlow(page, request, { phone: false })
  })
})
