import { test } from '@playwright/test'

import { fakeUrl, runEnvioFlow } from './m11-envio-flow'

// The milestone 11 management flow against the real stack at desktop width, with the fake
// Melhor Envio (see admin.spec.ts for how to run the stack, deploy/README.md "Shipping locally"
// for the fake, and m11-envio-flow.ts for the flow). Needs E2E_FAKEME_URL, the fake's address
// (http://localhost:$FAKEME_PORT), and a stack started with MELHOR_ENVIO_ENABLED=true and
// COMPOSE_PROFILES=shipping. The phone twin is phone-envio.spec.ts.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Envio against the real stack and the fake Melhor Envio', () => {
  test.skip(!realStack || fakeUrl === '', 'set E2E_BASE_URL and E2E_FAKEME_URL to run against `make stack-up` with MELHOR_ENVIO_ENABLED=true')

  test.setTimeout(240_000)

  test('the Dono connects Melhor Envio, a client orders with a carrier option, the Admin buys the label and the webhook hands the order over', async ({ page, request }) => {
    await runEnvioFlow(page, request, { phone: false })
  })
})
