import { test } from '@playwright/test'

import { runFreteFlow } from './m11-store-flow'

// The milestone 11 store page flow against the real stack at desktop width (see admin.spec.ts for
// how to run it, and m11-store-flow.ts for the flow): a client calculates the frete, chooses an
// option, places the order with the frete outside the sinal, and sees Envio once the store types a
// tracking code. The phone twin is phone-store-frete.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Calcular frete and Envio against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL to run against `make stack-up`')

  test.setTimeout(180_000)

  test('a client calculates the frete, chooses an option and follows the package', async ({ page, request }) => {
    await runFreteFlow(page, request, { phone: false })
  })
})
