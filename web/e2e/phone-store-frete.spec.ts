import { test } from '@playwright/test'

import { runFreteFlow } from './m11-store-flow'

// The phone twin of store-frete.spec.ts: the same flow at 390 x 844 with touch, where it also checks
// that nothing scrolls sideways and that the frete controls are 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Calcular frete and Envio against the real stack, on a phone', () => {
  test.skip(!realStack, 'set E2E_BASE_URL to run against `make stack-up`')

  test.setTimeout(180_000)

  test('a client calculates the frete, chooses an option and follows the package', async ({ page, request }) => {
    await runFreteFlow(page, request, { phone: true })
  })
})
