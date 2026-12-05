import type { BillingInvoice, PlanCycle, PlanFeature, PlanKey, PlanOffer } from '@encomendo/api'

import { formatCivilDate, formatDays, formatFeeRate, formatMoney } from '../../../format'

/**
 * The words of Configurações › Plano, from docs/product/design-document.md,
 * "Planos e assinatura (ADR 0049)". Every amount, date and rate is the
 * backend's; this file only words them. The two display differences it
 * works out (days left, and "Economize") are noted where they are.
 */

/** planOrder is the order the cards are drawn in: the lowest rank first. */
export const planOrder: PlanKey[] = ['basico', 'profissional', 'avancado']

/** planName is the plan's name as the customer reads it. */
export function planName(plan: PlanKey): string {
  switch (plan) {
    case 'basico':
      return 'Básico'
    case 'profissional':
      return 'Profissional'
    case 'avancado':
      return 'Avançado'
  }
}

/** cycleWord is "mensal" or "anual". */
export function cycleWord(cycle: PlanCycle): string {
  return cycle === 'monthly' ? 'mensal' : 'anual'
}

/** planLabel is "Básico mensal", the plan with its cycle. */
export function planLabel(choice: { plan: PlanKey; cycle: PlanCycle }): string {
  return `${planName(choice.plan)} ${cycleWord(choice.cycle)}`
}

/** money shows integer cents as "R$ 50,00"; billing is always in reais. */
export function money(cents: number): string {
  return formatMoney(cents, 'BRL')
}

/** featureName is what a plan feature is called on the screens. */
export function featureName(feature: PlanFeature): string {
  switch (feature) {
    case 'ads':
      return 'Anúncios'
    case 'leads':
      return 'Interessados'
    case 'campaigns':
      return 'Campanhas de WhatsApp'
  }
}

/** planCopy is each plan's list of what it includes, as the design document words it. */
export const planCopy: Record<PlanKey, string> = {
  basico: 'Pedidos, compras, estoque, produção, página da loja, pagamento online e envio.',
  profissional: 'Tudo do Básico, mais Anúncios na Meta (Instagram, Facebook e WhatsApp), Interessados e Campanhas de WhatsApp.',
  avancado: 'Tudo do Profissional, com a menor taxa por venda.',
}

/** offerFor finds the catalogue row of a plan and cycle, at the version a subscription holds when given. */
export function offerFor(offers: PlanOffer[], choice: { plan: PlanKey; cycle: PlanCycle; version?: number }): PlanOffer | undefined {
  const same = offers.filter((offer) => offer.plan === choice.plan && offer.cycle === choice.cycle)
  return same.find((offer) => offer.version === choice.version) ?? same[0]
}

/**
 * priceLine is the card's price and rate: "R$ 50,00/mês · Taxa de 1% por
 * venda online" (only the Básico card says "por venda online") or the yearly
 * "R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00".
 */
export function priceLine(offer: PlanOffer, saving: number | null): string {
  const rate = `Taxa de ${formatFeeRate(offer.feeBasisPoints)}${offer.plan === 'basico' && offer.cycle === 'monthly' ? ' por venda online' : ''}`
  if (offer.cycle === 'monthly') return `${money(offer.priceCents)}/mês · ${rate}`
  return `${money(offer.priceCents)}/ano · ${rate}${saving !== null && saving > 0 ? ` · Economize ${money(saving)}` : ''}`
}

/**
 * yearlySaving is what a yearly plan saves against twelve months of the same
 * plan, "Economize R$ 100,00". The catalogue carries no such field, so it is the
 * difference of two catalogue prices, shown and never charged.
 */
export function yearlySaving(offers: PlanOffer[], plan: PlanKey): number | null {
  const monthly = offerFor(offers, { plan, cycle: 'monthly' })
  const yearly = offerFor(offers, { plan, cycle: 'yearly' })
  if (monthly === undefined || yearly === undefined) return null
  return monthly.priceCents * 12 - yearly.priceCents
}

/** invoiceKind is the second line of an invoice: what it is for. */
export function invoiceKind(kind: BillingInvoice['kind']): string {
  switch (kind) {
    case 'first':
      return 'Primeira fatura'
    case 'renewal':
      return 'Renovação'
    case 'proration':
      return 'Mudança de plano'
    case 'reactivation':
      return 'Reativação'
  }
}

/** invoiceState is the invoice's state in words; `today` (the store's day) tells an open one past its due date from one still to come. */
export function invoiceState(invoice: BillingInvoice, today: string): string {
  switch (invoice.state) {
    case 'paid':
      return `Paga em ${formatCivilDate((invoice.paidAt ?? invoice.dueOn).slice(0, 10))}`
    case 'void':
      return 'Cancelada'
    case 'open':
      return invoice.dueOn < today ? 'Vencida' : `Em aberto · vence ${formatCivilDate(invoice.dueOn)}`
  }
}

/**
 * daysBetween is the number of calendar days from one civil day to another
 * ("2026-12-05" to "2026-12-08" is 3). It is only for "faltam {n} dias", a
 * display of two dates the API sent; no deadline or amount is worked out from it.
 */
export function daysBetween(from: string, to: string): number {
  const day = 24 * 60 * 60 * 1000
  return Math.round((Date.parse(`${to}T12:00:00Z`) - Date.parse(`${from}T12:00:00Z`)) / day)
}

/** daysLeft is "3 dias", the days from today to a day, never below zero. */
export function daysLeft(today: string, day: string): string {
  return formatDays(Math.max(0, daysBetween(today, day)))
}

export { formatCivilDate }
