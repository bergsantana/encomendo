import { expect, test } from '@playwright/test'

import { runDeleteAccountFlow } from './m8-delete-flow'
import { mailpitUrl } from './support'

// The same flow as store-delete-account.spec.ts at phone size (ADR 0029), in
// the `phone` project of playwright.config.ts: 390 x 844 with touch, against
// the real stack. The store app is phone first: nothing may scroll sideways
// and the buttons must be 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('deleting the client account at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('a client deletes the account from a phone', async ({ page, request }) => {
    await runDeleteAccountFlow(page, request, { phone: true })
  })
})
