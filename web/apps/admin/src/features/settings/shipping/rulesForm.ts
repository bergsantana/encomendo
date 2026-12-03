import type { SaveShippingRulesRequest, ShippingRegion, ShippingRule, ShippingRuleInput, UF } from '@encomendo/api'

import type { FieldCheck } from '../../../composables/useForm'
import { centsToText, parseCents } from '../../../format'
import { isUF } from '../../clientes/customerForm'

/** maxRules is how many rules the "Tabela de frete" holds. */
export const maxRules = 30
/** maxCepRanges is how many "Faixas de CEP" one rule holds. */
export const maxCepRanges = 20
const maxFreightCents = 1_000_000

/** regionChoices are the "Região" options, in the design document's words. */
export const regionChoices: readonly { value: ShippingRegion; label: string }[] = [
  { value: 'all', label: 'Todo o Brasil' },
  { value: 'states', label: 'Estados (UF)' },
  { value: 'cep_ranges', label: 'Faixas de CEP' },
]

/** isRegion narrows what a select gave back to a region. */
export function isRegion(value: string): value is ShippingRegion {
  return regionChoices.some((choice) => choice.value === value)
}

/** RangeDraft is one "De" and "Até" of "Faixas de CEP", as typed. */
export interface RangeDraft {
  from: string
  to: string
}

/**
 * RuleDraft is one rule of the "Tabela de frete" as the form holds it: the
 * texts as typed. `key` only tells rows apart while they are moved; it is
 * never sent. `id` is kept for a saved rule so the server keeps it.
 */
export interface RuleDraft {
  key: number
  id?: string
  label: string
  /** region is '' until one is chosen. */
  region: ShippingRegion | ''
  states: UF[]
  cepRanges: RangeDraft[]
  price: string
  days: string
  /** freeAbove is "Grátis acima de"; blank means the frete is always charged. */
  freeAbove: string
}

let nextKey = 0

/** newRule is "Adicionar regra": a rule for all of Brazil with nothing filled. */
export function newRule(): RuleDraft {
  nextKey += 1
  return { key: nextKey, label: '', region: 'all', states: [], cepRanges: [], price: '', days: '', freeAbove: '' }
}

/** rulesFromSettings fills the form with the rules the API sent, in order. */
export function rulesFromSettings(rules: readonly ShippingRule[]): RuleDraft[] {
  return rules.map((rule) => {
    nextKey += 1
    return {
      key: nextKey,
      id: rule.id,
      label: rule.label,
      region: rule.region,
      states: [...rule.states],
      cepRanges: rule.cepRanges.map((range) => ({ from: range.from, to: range.to })),
      price: centsToText(rule.price.cents),
      days: String(rule.days),
      freeAbove: rule.freeAbove === undefined ? '' : centsToText(rule.freeAbove.cents),
    }
  })
}

/** moveRule returns the rows with the one at `index` moved by `step` (-1 up, 1 down); out of range leaves them as they are. */
export function moveRule(rules: readonly RuleDraft[], index: number, step: -1 | 1): RuleDraft[] {
  const target = index + step
  const moved = [...rules]
  const row = moved[index]
  if (row === undefined || target < 0 || target >= moved.length) return moved
  moved.splice(index, 1)
  moved.splice(target, 0, row)
  return moved
}

const digits = (text: string): string => text.replace(/\D/g, '')
const isCep = (text: string): boolean => digits(text).length === 8

/** ruleField names a rule's field the way the API reports it, `rules[2].price`-style, so errors match. */
export function ruleField(index: number, field: string): string {
  return `rules[${index}].${field}`
}

function priceOk(text: string): boolean {
  const cents = parseCents(text)
  return cents !== null && cents >= 0 && cents <= maxFreightCents
}

function daysOk(text: string): boolean {
  return /^\d+$/.test(text.trim()) && Number(text.trim()) <= 60
}

function rangeChecks(rule: RuleDraft, index: number): FieldCheck[] {
  const checks: FieldCheck[] = [
    [ruleField(index, 'cepRanges'), String(rule.cepRanges.length), 'Informe ao menos uma faixa de CEP.', (count) => Number(count) >= 1],
    [ruleField(index, 'cepRanges'), String(rule.cepRanges.length), 'Use até 20 faixas de CEP.', (count) => Number(count) <= maxCepRanges],
  ]
  rule.cepRanges.forEach((range, at) => {
    const from = ruleField(index, `cepRanges[${at}].from`)
    const to = ruleField(index, `cepRanges[${at}].to`)
    checks.push([from, range.from, 'Confira o CEP: use 8 dígitos.', isCep])
    checks.push([to, range.to, 'Confira o CEP: use 8 dígitos.', isCep])
    // Both are 8-digit strings, so comparing them as text is comparing the numbers.
    if (isCep(range.from) && isCep(range.to)) checks.push([from, range.from, 'O CEP inicial vem antes do final.', () => digits(range.from) <= digits(range.to)])
  })
  return checks
}

function ruleChecks(rule: RuleDraft, index: number): FieldCheck[] {
  const checks: FieldCheck[] = [
    [ruleField(index, 'label'), rule.label.trim(), 'Informe o nome da regra.'],
    [ruleField(index, 'label'), rule.label.trim(), 'Use um nome de até 40 caracteres.', (text) => text.length <= 40],
    [ruleField(index, 'region'), rule.region, 'Escolha a região.'],
    [ruleField(index, 'priceCents'), rule.price, 'Use um frete de R$ 0,00 a R$ 10.000,00.', priceOk],
    [ruleField(index, 'days'), rule.days, 'Use de 0 a 60 dias úteis.', daysOk],
    [ruleField(index, 'freeAboveCents'), rule.freeAbove, 'Use um valor maior que zero.', (text) => text.trim() === '' || (parseCents(text) ?? 0) > 0],
  ]
  if (rule.region === 'states') checks.push([ruleField(index, 'states'), String(rule.states.length), 'Escolha ao menos uma UF.', (count) => Number(count) >= 1])
  if (rule.region === 'cep_ranges') checks.push(...rangeChecks(rule, index))
  return checks
}

/** rulesChecks are the checks run before "Salvar tabela", in the design document's words; the API checks the same rules again. */
export function rulesChecks(rules: readonly RuleDraft[]): FieldCheck[] {
  return [['rules', String(rules.length), 'Use até 30 regras.', (count) => Number(count) <= maxRules], ...rules.flatMap(ruleChecks)]
}

function toRuleInput(rule: RuleDraft): ShippingRuleInput {
  const region = rule.region === '' ? 'all' : rule.region
  const freeAbove = parseCents(rule.freeAbove)
  return {
    ...(rule.id === undefined ? {} : { id: rule.id }),
    label: rule.label.trim(),
    region,
    // A field of another region kind is left out, so a rule changed from UFs to all of Brazil carries no stale list.
    ...(region === 'states' ? { states: rule.states.filter(isUF) } : {}),
    ...(region === 'cep_ranges' ? { cepRanges: rule.cepRanges.map((range) => ({ from: digits(range.from), to: digits(range.to) })) } : {}),
    priceCents: parseCents(rule.price) ?? 0,
    days: Number(rule.days.trim()),
    ...(rule.freeAbove.trim() === '' || freeAbove === null ? {} : { freeAboveCents: freeAbove }),
  }
}

/** toRulesRequest builds the body of "Salvar tabela": every rule, in order, with the settings' version. The checks must have passed. */
export function toRulesRequest(rules: readonly RuleDraft[], version: number): SaveShippingRulesRequest {
  return { rules: rules.map(toRuleInput), version }
}
