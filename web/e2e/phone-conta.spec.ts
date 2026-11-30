import { expect, test } from '@playwright/test'

import { runContaFlow } from './m8-conta-flow'
import { mailpitUrl } from './support'

// The same flow as conta.spec.ts at phone size (ADR 0029), in the `phone`
// project of playwright.config.ts: 390 x 844 with touch, against the real
// stack. Minha conta must fit the width and its switch must be 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Minha conta at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(240_000)

  test('the switch and its email work from a phone', async ({ page, request, browser }) => {
    await runContaFlow(page, request, browser, { phone: true })
  })
})
