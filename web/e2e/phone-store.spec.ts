import { expect, test } from '@playwright/test'

import { runStoreFlow } from './m7-store-flow'
import { mailpitUrl } from './support'

// The same flow as store-real.spec.ts at phone size (ADR 0029), in the `phone`
// project of playwright.config.ts: 390 x 844 with touch, against the real
// stack. Besides the flow, every step of the store page must fit the width
// with nothing sideways, and its controls must be 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('the store page at phone size, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL (and E2E_MAILPIT_URL) to run against `make stack-up`')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(180_000)

  test('a client orders from a phone, pays the sinal through Asaas, and the order is in Minhas encomendas', async ({ page, request }) => {
    await runStoreFlow(page, request, { phone: true })
  })
})
