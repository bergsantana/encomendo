import { test } from '@playwright/test'

import { fakeUrl, runEnvioFlow } from './m11-envio-flow'

// The phone twin of envio.spec.ts: the same flow at 390 x 844 with touch, where it also checks
// that nothing scrolls sideways and that the controls are 48 px tall.
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('Envio against the real stack and the fake Melhor Envio, on a phone', () => {
  test.skip(!realStack || fakeUrl === '', 'set E2E_BASE_URL and E2E_FAKEME_URL to run against `make stack-up` with MELHOR_ENVIO_ENABLED=true')

  test.setTimeout(240_000)

  test('the Dono connects Melhor Envio, a client orders with a carrier option, the Admin buys the label and the webhook hands the order over', async ({ page, request }) => {
    await runEnvioFlow(page, request, { phone: true })
  })
})
