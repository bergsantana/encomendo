import { describe, expect, it } from 'vitest'

import { cycleWord, daysBetween, daysLeft, invoiceKind, invoiceState, offerFor, planLabel, planName, priceLine, yearlySaving } from './labels'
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

  it('says the saving of a yearly plan as the difference of two catalogue prices', () => {
    expect(yearlySaving(offers, 'basico')).toBe(10000)
    expect(yearlySaving(offers, 'profissional')).toBe(52000)
    expect(yearlySaving(offers, 'avancado')).toBe(84000)
    expect(yearlySaving(offers.filter((offer) => offer.cycle === 'monthly'), 'basico')).toBeNull()
  })

  it('writes the price line of a card, and only Básico says "por venda online"', () => {
    const lines = offers.map((offer) => priceLine(offer, yearlySaving(offers, offer.plan)).replace(/\xa0/g, ' '))
    expect(lines).toEqual([
      'R$ 50,00/mês · Taxa de 1% por venda online',
      'R$ 500,00/ano · Taxa de 0,85% · Economize R$ 100,00',
      'R$ 110,00/mês · Taxa de 0,7%',
      'R$ 800,00/ano · Taxa de 0,6% · Economize R$ 520,00',
      'R$ 220,00/mês · Taxa de 0,25%',
      'R$ 1.800,00/ano · Taxa de 0,21% · Economize R$ 840,00',
    ])
  })

  it('tells an open invoice past its due day from one still to come, and words a paid and a void one', () => {
    expect(invoiceState(invoiceOf({ dueOn: '2026-12-10' }), '2026-12-05')).toBe('Em aberto · vence 10/12/2026')
    expect(invoiceState(invoiceOf({ dueOn: '2026-12-10' }), '2026-12-10')).toBe('Em aberto · vence 10/12/2026')
    expect(invoiceState(invoiceOf({ dueOn: '2026-12-04' }), '2026-12-05')).toBe('Vencida')
    expect(invoiceState(invoiceOf({ state: 'paid', paidAt: '2026-12-02T23:30:00Z' }), '2026-12-05')).toBe('Paga em 02/12/2026')
    expect(invoiceState(invoiceOf({ state: 'void' }), '2026-12-05')).toBe('Cancelada')
  })

  it('counts the days between two civil days, across a month, and never below zero in a sentence', () => {
    expect(daysBetween('2026-12-05', '2026-12-08')).toBe(3)
    expect(daysBetween('2026-12-30', '2027-01-02')).toBe(3)
    expect(daysLeft('2026-12-05', '2026-12-06')).toBe('1 dia')
    expect(daysLeft('2026-12-05', '2026-12-09')).toBe('4 dias')
    expect(daysLeft('2026-12-05', '2026-12-01')).toBe('0 dias')
  })
})
