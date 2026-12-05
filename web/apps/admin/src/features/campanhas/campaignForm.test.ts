import { describe, expect, it } from 'vitest'

import { audienceOf, campaignChecks, draftOf, emptyCampaignDraft, toCampaignRequest } from './campaignForm'
import { audienceWord, consentCloseWord, consentSourceWord, firstWord, peopleWord } from './labels'
import { campaign } from './testkit'

// The form of "Nova campanha" (ADR 0043, phase 5): who receives, the checks and
// the words of the rows.

describe('audienceOf', () => {
  it('is nothing until the audience is whole', () => {
    expect(audienceOf(emptyCampaignDraft())).toBeNull()
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'leads' })).toBeNull()
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'recent_customers', days: '0' })).toBeNull()
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'recent_customers', days: '366' })).toBeNull()
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'recent_customers', days: '9,5' })).toBeNull()
  })

  it('reads each kind', () => {
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'all_consented' })).toEqual({ kind: 'all_consented' })
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'recent_customers', days: '365' })).toEqual({ kind: 'recent_customers', days: 365 })
    expect(audienceOf({ ...emptyCampaignDraft(), kind: 'leads', leadStatus: 'lost' })).toEqual({ kind: 'leads', leadStatus: 'lost' })
  })

  it('starts the days at 90', () => {
    expect(emptyCampaignDraft().days).toBe('90')
  })
})

describe('campaignChecks', () => {
  const wrong = (draft: ReturnType<typeof emptyCampaignDraft>) => campaignChecks(draft).filter(([, value, , isValid = (text: string) => text !== '']) => !isValid(value)).map(([field]) => field)

  it('asks the name, the template and the audience of an empty form', () => {
    expect(wrong(emptyCampaignDraft())).toEqual(['name', 'templateId', 'audience'])
  })

  it('counts the name in letters, up to 100', () => {
    const filled = { ...emptyCampaignDraft(), templateId: 't', kind: 'all_consented' as const }

    expect(wrong({ ...filled, name: 'x'.repeat(101) })).toEqual(['name'])
    expect(wrong({ ...filled, name: 'x'.repeat(100) })).toEqual([])
  })

  it('asks the days and the status that go with the kind', () => {
    const filled = { ...emptyCampaignDraft(), name: 'Verão', templateId: 't' }

    expect(wrong({ ...filled, kind: 'recent_customers', days: 'abc' })).toEqual(['audience.days'])
    expect(wrong({ ...filled, kind: 'leads' })).toEqual(['audience.leadStatus'])
  })
})

describe('the draft', () => {
  it('goes back and forth between a saved campaign and a request', () => {
    const draft = draftOf(campaign({ name: 'Verão', audience: { kind: 'leads', leadStatus: 'talking' } }))

    expect(draft).toMatchObject({ name: 'Verão', kind: 'leads', leadStatus: 'talking' })
    expect(toCampaignRequest({ ...draft, name: ' Verão 2 ' })).toEqual({ name: 'Verão 2', templateId: draft.templateId, audience: { kind: 'leads', leadStatus: 'talking' } })
    expect(toCampaignRequest(emptyCampaignDraft())).toBeNull()
  })

  it('keeps the days of recent customers', () => {
    expect(draftOf(campaign({ audience: { kind: 'recent_customers', days: 30 } })).days).toBe('30')
  })
})

describe('the words', () => {
  it('says who receives, in the words of the list', () => {
    expect(audienceWord({ kind: 'all_consented' })).toBe('Todos que aceitaram')
    expect(audienceWord({ kind: 'recent_customers', days: 90 })).toBe('Clientes com pedido nos últimos 90 dias')
    expect(audienceWord({ kind: 'leads', leadStatus: 'converted' })).toBe('Interessados: Viraram pedido')
  })

  it('counts people and takes the first word of a name', () => {
    expect(peopleWord(1)).toBe('1 pessoa')
    expect(peopleWord(1200)).toBe('1.200 pessoas')
    expect(firstWord('  Ana  Souza ')).toBe('Ana')
    expect(firstWord('')).toBe('')
  })

  it('words an aceite without the member who gave it, or the order', () => {
    expect(consentSourceWord({ source: 'staff', givenAt: '2026-12-01T12:00:00Z' })).toBe('Marcado por a equipe a pedido da pessoa')
    expect(consentSourceWord({ source: 'finalizar', givenAt: '2026-12-01T12:00:00Z' })).toBe('Marcou ao fazer o pedido na página da loja')
    expect(consentCloseWord({ source: 'staff', givenAt: '2026-12-01T12:00:00Z', closeSource: 'staff' })).toBe('a equipe parou o envio a pedido da pessoa')
  })
})
