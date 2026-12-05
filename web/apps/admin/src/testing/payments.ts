import type { ChargeAttempt, OrderCharge, PaymentAccount } from '@encomendo/api'

import { brl } from './orders'

/**
 * Fixtures for the online payment screens (ADR 0039): the owner's Asaas
 * account in each state, and the order's Cobranças as the API sends them. The
 * Taxa do Encomendo (`fee`, `feeRefunded`) is written out only by the helpers
 * that stand for the owner's answer, as the API leaves the keys out for every
 * other role.
 */

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

/** noAccount is a store that has not opened its Asaas account. */
export const noAccount: PaymentAccount = {
  exists: false,
  approved: false,
  anticipation: false,
  anticipationAvailable: false,
  ownRates: false,
  termsAccepted: 0,
  termsCurrent: 1,
  termsLabel: '2026-12-02',
  needsTerms: false,
  minimum: brl(500),
  anticipationCost: null,
  anticipationEstimate: null,
  feeBasisPoints: 100,
}

/** accountIn is an account in the given state; an approved one has its settings. */
export function accountIn(state: NonNullable<PaymentAccount['state']>, overrides: Partial<PaymentAccount> = {}): PaymentAccount {
  const approved = state === 'approved'
  return {
    ...noAccount,
    exists: true,
    id: id(7001),
    state,
    approved,
    anticipation: false,
    anticipationAvailable: approved,
    installmentCost: 'store',
    ownRates: approved,
    termsAccepted: 1,
    ...overrides,
  }
}

/** attempt is one Pix or card try; the defaults are a confirmed Pix of R$ 300,00. */
export function attempt(overrides: Partial<ChargeAttempt> = {}): ChargeAttempt {
  return {
    id: id(8101),
    method: 'pix',
    installments: 1,
    amount: brl(30000),
    cardSurcharge: brl(0),
    total: brl(30000),
    state: 'confirmed',
    refunded: brl(0),
    refundable: brl(30000),
    refundWholeOnly: false,
    paymentId: id(5001),
    pixExpiresAt: null,
    createdAt: '2026-12-02T15:00:00Z',
    ...overrides,
  }
}

/** charge is a Cobrança; the defaults are an open staff sinal of R$ 300,00 with no attempt yet. */
export function charge(overrides: Partial<OrderCharge> = {}): OrderCharge {
  return {
    id: id(8001),
    orderId: id(1001),
    kind: 'deposit',
    amount: brl(30000),
    origin: 'staff',
    state: 'open',
    expiresAt: '2026-12-05T15:00:00Z',
    createdBy: id(2001),
    createdAt: '2026-12-02T15:00:00Z',
    needsRefund: false,
    attempts: [],
    events: [],
    ...overrides,
  }
}
