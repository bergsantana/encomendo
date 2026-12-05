import { describe, expect, it } from 'vitest'

import { bodyProblem, emptyTemplateDraft, preview, templateChecks, toTemplateRequest, usesFirstName } from './newTemplateForm'

// The checks of "Novo modelo" (ADR 0043, phase 5), in the words of the design
// document; the server checks the same rules again.

describe('bodyProblem', () => {
  it.each([
    ['', 'Escreva a mensagem.'],
    ['   ', 'Escreva a mensagem.'],
    ['a'.repeat(1025), 'A mensagem é longa demais.'],
    ['Oi {{1}}, {{1}}!', 'Use {{1}}, o primeiro nome, uma vez só.'],
    ['Oi {{nome}}!', 'Só {{1}}, o primeiro nome, pode ficar entre chaves duplas.'],
    ['Oi {{2}}!', 'Só {{1}}, o primeiro nome, pode ficar entre chaves duplas.'],
    ['{{1}}, chegou!', 'A mensagem não pode começar nem terminar com {{1}}.'],
    ['Chegou, {{1}}', 'A mensagem não pode começar nem terminar com {{1}}.'],
  ])('refuses %j', (body, message) => {
    expect(bodyProblem(body)).toBe(message)
  })

  it.each(['Oi, {{1}}! Chegou.', 'Chegaram os kits de verão.', 'a'.repeat(1024)])('takes %j', (body) => {
    expect(bodyProblem(body)).toBeNull()
  })
})

describe('the message', () => {
  it('reads {{1}} as Maria, and knows when it uses the first name', () => {
    expect(preview('Oi, {{1}}! Chegou.')).toBe('Oi, Maria! Chegou.')
    expect(usesFirstName('Oi, {{1}}!')).toBe(true)
    expect(usesFirstName('Oi!')).toBe(false)
  })
})

describe('templateChecks', () => {
  const fieldsOf = (draft: ReturnType<typeof emptyTemplateDraft>) => templateChecks(draft).filter(([, value, , isValid = (text: string) => text !== '']) => !isValid(value)).map(([field]) => field)

  it('asks the name and the message of an empty form', () => {
    expect(fieldsOf(emptyTemplateDraft())).toEqual(['name', 'body'])
  })

  it('counts the name in characters and the button text in letters', () => {
    const draft = { ...emptyTemplateDraft(), name: 'x'.repeat(61), body: 'Oi!', buttonKind: 'page' as const, buttonLabel: 'a'.repeat(26) }

    expect(fieldsOf(draft)).toEqual(['name', 'button.label'])
  })

  it('asks the kit or the item a button leads to, and nothing for the page or "Monte o seu"', () => {
    const base = { ...emptyTemplateDraft(), name: 'Verão', body: 'Oi!' }

    expect(fieldsOf({ ...base, buttonKind: 'kit' })).toEqual(['button.target'])
    expect(fieldsOf({ ...base, buttonKind: 'item' })).toEqual(['button.target'])
    expect(fieldsOf({ ...base, buttonKind: 'page' })).toEqual([])
    expect(fieldsOf({ ...base, buttonKind: 'build' })).toEqual([])
  })
})

describe('toTemplateRequest', () => {
  it('trims, and sends no button without one', () => {
    expect(toTemplateRequest({ ...emptyTemplateDraft(), name: ' Verão ', body: ' Oi! ' })).toEqual({ name: 'Verão', body: 'Oi!' })
  })

  it('sends the id only for a kit or an item', () => {
    const base = { ...emptyTemplateDraft(), name: 'Verão', body: 'Oi!', buttonLabel: ' Ver ' }

    expect(toTemplateRequest({ ...base, buttonKind: 'kit', target: { id: 'k1', name: 'Kit' } }).button).toEqual({ label: 'Ver', target: { kind: 'kit', id: 'k1' } })
    expect(toTemplateRequest({ ...base, buttonKind: 'build', target: { id: 'k1', name: 'Kit' } }).button).toEqual({ label: 'Ver', target: { kind: 'build' } })
  })
})
