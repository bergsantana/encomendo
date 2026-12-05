import { describe, expect, it } from 'vitest'

import { cycleWord, installmentsLine, invoiceKind, invoiceState, offerFor, planLabel, planName, priceLine } from './labels'
import { invoiceOf, offers } from './testkit'

describe('the words of Plano', () => {
  it('names the plans and the cycles', () => {
    expect(planName('basico')).toBe('Básico')
    expect(planName('avancado')).toBe('Avançado')
    expect(cycleWord('monthly')).toBe('mensal')
    expect(planLabel({ plan: 'profissional', cycle: 'yearly' })).toBe('Profissional anual')
  })

  it('names what each invoice is for', () => {
    expect(['first', 'renewal', 'proration', 'reactivation'].map((kind) => invoiceKind(kind as 'first'))).toEqual(['Primeira fatura', 'Renovação', 'Mudança de plano', 'Reativação'])
  })

  it('finds an offer by plan and cycle, at the version asked when there is one', () => {
    const second = { ...offers.filter((offer) => offer.plan === 'basico')[0], plan: 'basico' as const, cycle: 'monthly' as const, version: 2, priceCents: 5500, feeBasisPoints: 100, rank: 1, features: [] }
    expect(offerFor(offers, { plan: 'basico', cycle: 'monthly' })?.priceCents).toBe(5000)
    expect(offerFor([...offers, second], { plan: 'basico', cycle: 'monthly', version: 2 })?.priceCents).toBe(5500)
    expect(offerFor([...offers, second], { plan: 'basico', cycle: 'monthly', version: 9 })?.priceCents).toBe(5000)
  })

  it('writes the price line of a card with the catalogue\'s saving, and only Básico says "por venda online"', () => {
    const lines = offers.map((offer) => priceLine(offer).replace(/\xa0/g, ' '))
    expect(lines).toEqual([
      'R$ 50,00/mês · Taxa de 1% por venda online',
      'R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00',
      'R$ 110,00/mês · Taxa de 0,7%',
      'R$ 800,00/ano · Taxa de 0,6% · Economize R$ 520,00',
      'R$ 220,00/mês · Taxa de 0,25%',
      'R$ 1.800,00/ano · Taxa de 0,21% · Economize R$ 840,00',
    ])
  })

  it('words the state of an invoice from the API: "Vencida" is its overdue flag, "Paga em" its paid day', () => {
    expect(invoiceState(invoiceOf({ dueOn: '2026-12-10' }))).toBe('Em aberto · vence 10/12/2026')
    expect(invoiceState(invoiceOf({ dueOn: '2026-12-04', overdue: true }))).toBe('Vencida')
    expect(invoiceState(invoiceOf({ state: 'paid', paidAt: '2026-12-03T01:30:00Z', paidOn: '2026-12-02' }))).toBe('Paga em 02/12/2026')
    expect(invoiceState(invoiceOf({ state: 'void' }))).toBe('Cancelada')
  })

  it('says how an invoice paid in installments was paid, with the Acréscimo do cartão the API sent', () => {
    const paid = invoiceOf({ state: 'paid', paidOn: '2026-12-02', installments: 12, surchargeCents: 834 })
    expect(installmentsLine(paid)?.replace(/\xa0/g, ' ')).toBe('Paga no cartão em 12x · Acréscimo do cartão: R$ 8,34.')
    expect(installmentsLine(invoiceOf({ state: 'paid', paidOn: '2026-12-02' }))).toBeNull()
    expect(installmentsLine(invoiceOf())).toBeNull()
  })
})
