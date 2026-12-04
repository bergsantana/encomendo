import { describe, expect, it } from 'vitest'

import { budgetCents, coverChoice, defaultName, emptyDraft, formField, type NewAdDraft, stepErrors, stepOfField, toRequest, wholeRadius } from './newAdForm'

const manaus = { key: '2490299', name: 'Manaus', region: 'Amazonas' }

/** complete is a draft that passes every step. */
function complete(overrides: Partial<NewAdDraft> = {}): NewAdDraft {
  return {
    ...emptyDraft('2026-12-10'),
    targetKind: 'item',
    target: { id: 'item-1', name: 'Banco' },
    photo: 'photo-1',
    text: 'Texto',
    name: 'Banco',
    budget: '25,00',
    city: manaus,
    ...overrides,
  }
}

describe('a new ad', () => {
  it('starts as a visit ad from today, with no end and a 10 km radius', () => {
    const draft = emptyDraft('2026-12-10')

    expect(draft).toMatchObject({ kind: 'traffic', start: '2026-12-10', noEnd: true, radiusKm: '10', targetKind: '' })
    expect(draft.welcomeMessage).toBe('Olá! Que bom falar com você. Como podemos ajudar?')
  })

  it('names the ad after what it shows', () => {
    expect(defaultName({ targetKind: 'item', target: { id: '1', name: 'Banco' } })).toBe('Banco')
    expect(defaultName({ targetKind: 'build', target: null })).toBe('Monte o seu')
    expect(defaultName({ targetKind: 'page', target: null })).toBe('Página da loja')
    expect(defaultName({ targetKind: '', target: null })).toBe('')
  })

  it('reads money and the radius as numbers only when they are', () => {
    expect(budgetCents({ budget: '25,00' })).toBe(2500)
    expect(budgetCents({ budget: '1.234,5' })).toBe(123450)
    expect(budgetCents({ budget: '0' })).toBeNull()
    expect(budgetCents({ budget: 'abc' })).toBeNull()
    expect(wholeRadius('10')).toBe(10)
    expect(wholeRadius('1,5')).toBeNull()
    expect(wholeRadius('')).toBeNull()
  })
})

describe('the checks of each step', () => {
  it('passes a complete draft', () => {
    for (const step of [1, 2, 3] as const) expect(stepErrors(step, complete(), { cents: 600, text: 'R$ 6,00' })).toEqual({})
  })

  it('asks step 1 for what to advertise, a photo, a text and a name, with the contract\'s words', () => {
    expect(stepErrors(1, emptyDraft('2026-12-10'), null)).toEqual({
      target: 'Escolha o que anunciar.',
      photo: 'Escolha uma foto.',
      text: 'Escreva o texto do anúncio.',
      name: 'Dê um nome ao anúncio.',
    })
    expect(stepErrors(1, complete({ targetKind: 'kit', target: null }), null).target).toBe('Escolha o que anunciar.')
    expect(stepErrors(1, complete({ targetKind: 'build', target: null }), null).target).toBeUndefined()
  })

  it('checks the lengths of the text and the name', () => {
    expect(stepErrors(1, complete({ text: 'a'.repeat(501) }), null).text).toBe('O texto do anúncio é longo demais.')
    expect(stepErrors(1, complete({ text: 'a'.repeat(500) }), null).text).toBeUndefined()
    expect(stepErrors(1, complete({ name: 'n'.repeat(101) }), null).name).toBe('O nome é longo demais.')
  })

  it('checks only the fields of the chosen kind in step 2', () => {
    expect(stepErrors(2, complete({ kind: 'traffic', headline: 'h'.repeat(41) }), null).headline).toBe('Use um título de até 40 caracteres.')
    expect(stepErrors(2, complete({ kind: 'whatsapp', welcomeMessage: ' ' }), null).welcomeMessage).toBe('Escreva a mensagem de boas-vindas.')
    expect(stepErrors(2, complete({ kind: 'whatsapp', welcomeMessage: 'm'.repeat(301) }), null).welcomeMessage).toBe('A mensagem de boas-vindas é longa demais.')
    expect(stepErrors(2, complete({ kind: 'lead_form', headline: 'h'.repeat(41), welcomeMessage: '' }), null)).toEqual({})
  })

  it('checks the budget against the minimum once it is known', () => {
    expect(stepErrors(3, complete({ budget: '' }), null).budget).toBe('Informe o orçamento por dia.')
    expect(stepErrors(3, complete({ budget: '2,00' }), null).budget).toBeUndefined()
    expect(stepErrors(3, complete({ budget: '2,00' }), { cents: 600, text: 'R$ 6,00' }).budget).toBe('O orçamento mínimo por dia é R$ 6,00.')
    expect(stepErrors(3, complete({ budget: '6,00' }), { cents: 600, text: 'R$ 6,00' }).budget).toBeUndefined()
  })

  it('checks the city, the radius and the dates', () => {
    expect(stepErrors(3, complete({ city: null }), null).city).toBe('Escolha uma cidade.')
    expect(stepErrors(3, complete({ radiusKm: '0' }), null).radius).toBe('O raio vai de 1 a 80 km.')
    expect(stepErrors(3, complete({ radiusKm: '81' }), null).radius).toBe('O raio vai de 1 a 80 km.')
    expect(stepErrors(3, complete({ radiusKm: '80' }), null).radius).toBeUndefined()
    expect(stepErrors(3, complete({ start: '' }), null).start).toBe('Informe quando o anúncio começa.')
    expect(stepErrors(3, complete({ noEnd: false, end: '2026-12-10' }), null).end).toBe('O fim deve ser depois do início.')
    expect(stepErrors(3, complete({ noEnd: false, end: '2026-12-11' }), null).end).toBeUndefined()
    expect(stepErrors(3, complete({ noEnd: true, end: '2026-12-01' }), null).end).toBeUndefined()
  })
})

describe('the request', () => {
  it('sends an item ad of the visit kind with its title and no end', () => {
    expect(toRequest(complete({ headline: ' Banco ' }), 'BRL')).toEqual({
      name: 'Banco',
      kind: 'traffic',
      target: { kind: 'item', id: 'item-1' },
      photo: { source: 'catalog', photoId: 'photo-1' },
      text: 'Texto',
      headline: 'Banco',
      dailyBudget: { cents: 2500, currency: 'BRL' },
      area: { cityKey: '2490299', cityName: 'Manaus', region: 'Amazonas', radiusKm: 10 },
      schedule: { start: '2026-12-10' },
    })
  })

  it('sends "Monte o seu" and the page with no id, the cover, and an end date', () => {
    const request = toRequest(complete({ targetKind: 'build', target: null, photo: coverChoice, noEnd: false, end: '2026-12-29' }), 'BRL')

    expect(request.target).toEqual({ kind: 'build' })
    expect(request.photo).toEqual({ source: 'store_cover' })
    expect(request.schedule).toEqual({ start: '2026-12-10', end: '2026-12-29' })
    expect(toRequest(complete({ targetKind: 'page', target: null }), 'BRL').target).toEqual({ kind: 'page' })
  })

  it('sends the welcome message only with WhatsApp and the form only with Formulário', () => {
    const whatsapp = toRequest(complete({ kind: 'whatsapp', headline: 'x', welcomeMessage: ' Oi ' }), 'BRL')
    expect(whatsapp.welcomeMessage).toBe('Oi')
    expect(whatsapp.headline).toBeUndefined()
    expect(whatsapp.leadForm).toBeUndefined()

    const form = toRequest(complete({ kind: 'lead_form', asksEmail: true }), 'BRL')
    expect(form.leadForm).toEqual({ asksEmail: true, asksOptIn: false })
    expect(form.welcomeMessage).toBeUndefined()
  })
})

describe('where a refused field lives', () => {
  it('turns the API\'s paths into the form\'s fields and their steps', () => {
    expect(formField('dailyBudget')).toBe('budget')
    expect(formField('area.cityKey')).toBe('city')
    expect(formField('area.radiusKm')).toBe('radius')
    expect(formField('schedule.start')).toBe('start')
    expect(formField('schedule.end')).toBe('end')
    expect(formField('target.id')).toBe('target')
    expect(formField('photo.photoId')).toBe('photo')
    expect(formField('text')).toBe('text')
    expect([stepOfField('name'), stepOfField('headline'), stepOfField('leadForm'), stepOfField('budget'), stepOfField('city')]).toEqual([1, 2, 2, 3, 3])
  })
})
