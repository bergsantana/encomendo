import type { BillingInvoice, PlanCycle, PlanFeature, PlanKey, PlanOffer } from '@encomendo/api'

import { formatCivilDate, formatFeeRate, formatMoney } from '../../../format'

/**
 * The words of Configurações › Plano, from docs/product/design-document.md,
 * "Planos e assinatura (ADR 0049)". Every amount, date, rate and count of days
 * is the backend's (the savings, the days left, "Vencida"); this file only
 * words them.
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
 * "R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00", whose saving is the
 * catalogue's `yearlySavingCents`.
 */
export function priceLine(offer: PlanOffer): string {
  const rate = `Taxa de ${formatFeeRate(offer.feeBasisPoints)}${offer.plan === 'basico' && offer.cycle === 'monthly' ? ' por venda online' : ''}`
  if (offer.cycle === 'monthly') return `${money(offer.priceCents)}/mês · ${rate}`
  const saving = offer.yearlySavingCents ?? 0
  return `${money(offer.priceCents)}/ano · ${rate}${saving > 0 ? ` · Economize ${money(saving)}` : ''}`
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

/** invoiceState is the invoice's state in words; "Vencida" is the API's `overdue`. */
export function invoiceState(invoice: BillingInvoice): string {
  switch (invoice.state) {
    case 'paid':
      return invoice.paidOn === undefined ? 'Paga' : `Paga em ${formatCivilDate(invoice.paidOn)}`
    case 'void':
      return 'Cancelada'
    case 'open':
      return invoice.overdue ? 'Vencida' : `Em aberto · vence ${formatCivilDate(invoice.dueOn)}`
  }
}

/** installmentsLine is "Paga no cartão em 12x · Acréscimo do cartão: R$ 8,34.", for an invoice paid in installments; null for any other. */
export function installmentsLine(invoice: BillingInvoice): string | null {
  if (invoice.state !== 'paid' || invoice.installments === undefined) return null
  return `Paga no cartão em ${invoice.installments}x · Acréscimo do cartão: ${money(invoice.surchargeCents ?? 0)}.`
}
