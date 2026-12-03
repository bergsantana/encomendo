import { expect, test } from '@playwright/test'

import { accountFlow, cardFlow, latePaymentFlow, optionalSinalFlow, pixFlow } from './m10-payments-flow'
import { mailpitUrl } from './support'

// Milestone 10 (ADR 0039) on the real stack at 390 x 844 (ADR 0029), against
// the fake Asaas: see m10-payments-support.ts for the variables and
// deploy/README.md for the stack. The same flows run at desktop size in
// payments.spec.ts; here every key screen must also fit the width, and every
// sheet the screen, with its buttons in view (shot() checks both).
const realStack = process.env.E2E_BASE_URL !== undefined && process.env.E2E_BASE_URL !== ''

test.describe('online payments at phone size through the fake Asaas, against the real stack', () => {
  test.skip(!realStack, 'set E2E_BASE_URL, E2E_MAILPIT_URL and E2E_FAKEASAAS_URL to run against `make stack-up` with ASAAS_ENABLED=true')

  test.beforeEach(() => {
    expect(mailpitUrl, 'E2E_MAILPIT_URL must name Mailpit').not.toBe('')
  })

  test.setTimeout(240_000)
  // The fake's invoice pages are https with a certificate it makes at start (deploy/docker-compose.yml).
  test.use({ ignoreHTTPSErrors: true })

  test('the Dono opens the Asaas account, Asaas approves it and the client pays the installment cost', async ({ page, request }) => {
    await accountFlow(page, request, 'phone')
  })

  test('a store page order pays its sinal by Pix, the saldo by a Cobrança, and the Dono refunds part and all', async ({ page, request }) => {
    await pixFlow(page, request, 'phone')
  })

  test('a store page order pays its sinal by card in 3x, with the client paying the card cost', async ({ page, request }) => {
    await cardFlow(page, request, 'phone')
  })

  test('with "Pedir sinal" or every item\'s "Pede sinal" off, a store page order asks for none and the worker releases it', async ({ page, request }) => {
    await optionalSinalFlow(page, request, 'phone')
  })

  test('a change cancels the open Cobrança, and a Pix paid after the order shrank becomes "A devolver"', async ({ page, request }) => {
    await latePaymentFlow(page, request, 'phone')
  })
})
