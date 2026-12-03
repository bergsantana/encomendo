import type { ChargeAttempt, ChargeEvent, ChargeState, OrderCharge } from '@encomendo/api'
import { IconAlertTriangle, IconBan, IconCircleCheck, IconClock, IconReceiptRefund } from '@encomendo/ui'
import type { Component } from 'vue'

import { formatMoney } from '../../format'

/** ChargeStateView is how a Cobrança's state reads: the word, its icon and the tone of its tag (never colour alone). */
export interface ChargeStateView {
  label: string
  icon: Component
  tone: 'ready' | 'waiting' | 'alert' | 'planned' | 'neutral'
}

/**
 * chargeStateView words a Cobrança's state as the design document does
 * ("Aberta", "Paga", "Expirada", "Cancelada", "Devolvida", "Contestada", "A
 * devolver"). The state is the API's: an open staff Cobrança past its expiry
 * already reads `expired` there.
 */
export function chargeStateView(state: ChargeState): ChargeStateView {
  switch (state) {
    case 'open':
      return { label: 'Aberta', icon: IconClock, tone: 'waiting' }
    case 'paid':
      return { label: 'Paga', icon: IconCircleCheck, tone: 'ready' }
    case 'expired':
      return { label: 'Expirada', icon: IconClock, tone: 'neutral' }
    case 'cancelled':
      return { label: 'Cancelada', icon: IconBan, tone: 'neutral' }
    case 'refunded':
      return { label: 'Devolvida', icon: IconReceiptRefund, tone: 'planned' }
    case 'contested':
      return { label: 'Contestada', icon: IconAlertTriangle, tone: 'alert' }
    case 'to_refund':
      return { label: 'A devolver', icon: IconReceiptRefund, tone: 'alert' }
  }
}

/** holdsMoney says whether an attempt holds money Asaas can give back: paid, and not yet wholly returned. */
export function holdsMoney(attempt: ChargeAttempt): boolean {
  return attempt.state === 'confirmed' || attempt.state === 'received' || attempt.state === 'partially_refunded' || attempt.state === 'to_refund'
}

/** moneyAttempt is the attempt of a Cobrança that took the client's money (or gave part of it back), or undefined while none did. */
export function moneyAttempt(charge: OrderCharge): ChargeAttempt | undefined {
  return charge.attempts.find((attempt) => attempt.state !== 'pending' && attempt.state !== 'cancelled')
}

/** OnlinePayment is the Asaas attempt behind an order payment, and the Cobrança it belongs to (a refund names both). */
export interface OnlinePayment {
  charge: OrderCharge
  attempt: ChargeAttempt
}

/**
 * onlinePayments indexes the attempts that became an order payment by that
 * payment's id, so the payments table can say "Asaas" and how many
 * installments for exactly those payments. The attempt carries the card
 * surcharge and what went back, which the payment does not.
 */
export function onlinePayments(charges: readonly OrderCharge[]): ReadonlyMap<string, OnlinePayment> {
  const found = new Map<string, OnlinePayment>()
  for (const charge of charges) {
    for (const attempt of charge.attempts) {
      if (attempt.paymentId !== null) found.set(attempt.paymentId, { charge, attempt })
    }
  }
  return found
}

/** installmentsWord is "3x" for a card in installments; a Pix or a card in one payment has none. */
function installmentsWord(attempt: ChargeAttempt): string {
  return attempt.method === 'card' && attempt.installments > 1 ? ` ${attempt.installments}x` : ''
}

/** onlineForm is the "Forma" of an online payment: "Pix (Asaas)" or "Cartão de crédito (Asaas) 3x". */
export function onlineForm(attempt: ChargeAttempt): string {
  return attempt.method === 'pix' ? 'Pix (Asaas)' : `Cartão de crédito (Asaas)${installmentsWord(attempt)}`
}

/** ToRefund is a payment waiting to be given back: its Cobrança, the attempt that holds the money, and the amount. */
export interface ToRefund {
  charge: OrderCharge
  attempt: ChargeAttempt
}

/** toRefund lists the Cobranças in "A devolver" with the attempt to give back. A Cobrança with no attempt that holds money has nothing to refund and is left out. */
export function toRefund(charges: readonly OrderCharge[]): ToRefund[] {
  return charges.flatMap((charge) => {
    if (charge.state !== 'to_refund' && !charge.needsRefund) return []
    const attempt = charge.attempts.find((candidate) => candidate.state === 'to_refund') ?? charge.attempts.find(holdsMoney)
    return attempt === undefined ? [] : [{ charge, attempt }]
  })
}

/** contested lists the Cobranças the client contested on the card ("Contestada"), with the amount of the contested attempt. */
export function contested(charges: readonly OrderCharge[]): { charge: OrderCharge; amount: ChargeAttempt['amount'] }[] {
  return charges
    .filter((charge) => charge.state === 'contested')
    .map((charge) => ({ charge, amount: charge.attempts.find((attempt) => attempt.state === 'contested')?.amount ?? charge.amount }))
}

/**
 * chargeEventText words one thing done to a Cobrança, as the design document
 * does: "{quem} criou uma cobrança de {valor}", "{quem} cancelou a cobrança de
 * {valor}", "O sistema cancelou a cobrança de {valor} (o pedido mudou)" (no
 * author) and "{quem} pediu a devolução de {valor}". The API sends a name that
 * is empty for a person who left the team; the line then says "Alguém da
 * equipe" (not in the design document).
 */
export function chargeEventText(event: ChargeEvent): string {
  const amount = formatMoney(event.amount.cents, event.amount.currency)
  const system = event.by === null
  const who = event.by === null ? 'O sistema' : event.by.name === '' ? 'Alguém da equipe' : event.by.name
  switch (event.kind) {
    case 'created':
      return `${who} criou uma cobrança de ${amount}`
    case 'cancelled':
      return system ? `${who} cancelou a cobrança de ${amount} (o pedido mudou)` : `${who} cancelou a cobrança de ${amount}`
    case 'refund_requested':
      return `${who} pediu a devolução de ${amount}`
  }
}
