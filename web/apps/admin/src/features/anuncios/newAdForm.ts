import type { AdBudgetPlan, AdKind, MetaCity, NewAdRequest } from '@encomendo/api'

import { formatDays, formatMoney, parseCents } from '../../format'

/** Limits of the texts, the contract's (`NewAdRequest`): Encomendo's own, under Meta's. */
export const limits = { name: 100, text: 500, headline: 40, welcomeMessage: 300 } as const

/** radius is the range of "Raio", in kilometres, and what it starts at. */
export const radius = { min: 1, max: 80, start: 10 } as const

/** defaultWelcome is what "Mensagem de boas-vindas" starts with. */
export const defaultWelcome = 'Olá! Que bom falar com você. Como podemos ajudar?'

/** TargetKind is "O que você quer anunciar?": an item, a kit, "Monte o seu" or the store page. */
export type TargetKind = 'item' | 'kit' | 'build' | 'page'

/** Step is the position in "Novo anúncio", "1 de 3". */
export type Step = 1 | 2 | 3

/** coverMissing is what "Monte o seu" and the page say when the store page has no cover to use. */
const coverMissing = 'A loja ainda não tem foto de capa. Adicione em Página da loja.'

/** coverChoice is the value of the photo choice "Foto de capa da loja". */
export const coverChoice = 'cover'

/**
 * NewAdDraft is everything the three steps of "Novo anúncio" hold while the
 * store types. Texts stay text until the request is built; nothing here is a
 * price, a total or a date worked out.
 */
export interface NewAdDraft {
  targetKind: TargetKind | ''
  /** target is the chosen item or kit; null for "Monte o seu", the page, and before a choice. */
  target: { id: string; name: string } | null
  /** photo is `coverChoice` or the id of one of the target's photos; '' before a choice. */
  photo: string
  text: string
  name: string
  /** nameTouched stops the name following the target once the store typed its own. */
  nameTouched: boolean
  kind: AdKind
  headline: string
  welcomeMessage: string
  asksEmail: boolean
  asksOptIn: boolean
  /** budget is what was typed in "Orçamento por dia", in reais. */
  budget: string
  city: MetaCity | null
  radiusKm: string
  /** start and end are civil days, "YYYY-MM-DD"; '' is not set. */
  start: string
  end: string
  /** noEnd is "Sem data para terminar". */
  noEnd: boolean
}

/** emptyDraft is a new ad: a visit ad starting on `today`, with no end date. */
export function emptyDraft(today: string): NewAdDraft {
  return {
    targetKind: '',
    target: null,
    photo: '',
    text: '',
    name: '',
    nameTouched: false,
    kind: 'traffic',
    headline: '',
    welcomeMessage: defaultWelcome,
    asksEmail: false,
    asksOptIn: false,
    budget: '',
    city: null,
    radiusKm: String(radius.start),
    start: today,
    end: '',
    noEnd: true,
  }
}

/** defaultName is the ad's name before the store types its own: what the ad shows. */
export function defaultName(draft: Pick<NewAdDraft, 'targetKind' | 'target'>): string {
  if (draft.targetKind === 'build') return 'Monte o seu'
  if (draft.targetKind === 'page') return 'Página da loja'
  return draft.target?.name ?? ''
}

/** Errors maps a field of the form to the pt-BR message next to it. */
export type Errors = Record<string, string>

/** stepOfField says which step holds a field, so a refusal from the server can open that step. */
export function stepOfField(field: string): Step {
  if (['target', 'photo', 'text', 'name'].includes(field)) return 1
  if (['headline', 'welcomeMessage', 'leadForm'].includes(field)) return 2
  return 3
}

/** formField turns a field path of the API (`area.cityKey`, `schedule.start`) into the form's own field name. */
export function formField(path: string): string {
  if (path.startsWith('target')) return 'target'
  if (path.startsWith('photo')) return 'photo'
  if (path.startsWith('leadForm')) return 'leadForm'
  if (path === 'dailyBudget') return 'budget'
  if (path === 'area.radiusKm') return 'radius'
  if (path.startsWith('area')) return 'city'
  if (path === 'schedule.start') return 'start'
  if (path === 'schedule.end') return 'end'
  return path
}

/** budgetCents reads the typed budget as cents, or null when it is not an amount above zero. */
export function budgetCents(draft: Pick<NewAdDraft, 'budget'>): number | null {
  const cents = parseCents(draft.budget)
  return cents === null || cents <= 0 ? null : cents
}

/** wholeRadius reads the typed radius as a whole number of kilometres, or null. */
export function wholeRadius(text: string): number | null {
  return /^\d{1,3}$/.test(text.trim()) ? Number(text.trim()) : null
}

/**
 * stepErrors checks one step as the contract's `createAd` does, with its exact
 * texts, so a typo is caught before the call. The server checks all of it
 * again, and Meta's minimum is checked here only when it has been read.
 */
export function stepErrors(step: Step, draft: NewAdDraft, minimum: { cents: number; text: string } | null): Errors {
  const errors: Errors = {}
  if (step === 1) {
    if (draft.targetKind === '' || ((draft.targetKind === 'item' || draft.targetKind === 'kit') && draft.target === null)) errors.target = 'Escolha o que anunciar.'
    if (draft.photo === '') errors.photo = draft.targetKind === 'build' || draft.targetKind === 'page' ? coverMissing : 'Escolha uma foto.'
    if (draft.text.trim() === '') errors.text = 'Escreva o texto do anúncio.'
    else if (draft.text.length > limits.text) errors.text = 'O texto do anúncio é longo demais.'
    if (draft.name.trim() === '') errors.name = 'Dê um nome ao anúncio.'
    else if (draft.name.length > limits.name) errors.name = 'O nome é longo demais.'
  }
  if (step === 2) {
    if (draft.kind === 'traffic' && draft.headline.length > limits.headline) errors.headline = 'Use um título de até 40 caracteres.'
    if (draft.kind === 'whatsapp') {
      if (draft.welcomeMessage.trim() === '') errors.welcomeMessage = 'Escreva a mensagem de boas-vindas.'
      else if (draft.welcomeMessage.length > limits.welcomeMessage) errors.welcomeMessage = 'A mensagem de boas-vindas é longa demais.'
    }
  }
  if (step === 3) {
    const cents = budgetCents(draft)
    if (draft.budget.trim() === '' || cents === null) errors.budget = 'Informe o orçamento por dia.'
    else if (minimum !== null && cents < minimum.cents) errors.budget = `O orçamento mínimo por dia é ${minimum.text}.`
    if (draft.city === null) errors.city = 'Escolha uma cidade.'
    const km = wholeRadius(draft.radiusKm)
    if (km === null || km < radius.min || km > radius.max) errors.radius = 'O raio vai de 1 a 80 km.'
    if (draft.start === '') errors.start = 'Informe quando o anúncio começa.'
    if (!draft.noEnd && draft.end !== '' && draft.start !== '' && draft.end <= draft.start) errors.end = 'O fim deve ser depois do início.'
  }
  return errors
}

function targetInput(draft: NewAdDraft): NewAdRequest['target'] {
  if ((draft.targetKind === 'item' || draft.targetKind === 'kit') && draft.target !== null) return { kind: draft.targetKind, id: draft.target.id }
  return { kind: draft.targetKind === 'build' ? 'build' : 'page' }
}

/**
 * toRequest builds the body of `createAd` from a checked draft. Fields of the
 * other kinds are left out: the server refuses a headline on a WhatsApp ad.
 */
export function toRequest(draft: NewAdDraft, currency: string): NewAdRequest {
  const cents = budgetCents(draft) ?? 0
  const body: NewAdRequest = {
    name: draft.name.trim(),
    kind: draft.kind,
    target: targetInput(draft),
    photo: draft.photo === coverChoice ? { source: 'store_cover' } : { source: 'catalog', photoId: draft.photo },
    text: draft.text,
    dailyBudget: { cents, currency },
    area: { cityKey: draft.city?.key ?? '', cityName: draft.city?.name ?? '', region: draft.city?.region, radiusKm: wholeRadius(draft.radiusKm) ?? radius.start },
    schedule: draft.noEnd || draft.end === '' ? { start: draft.start } : { start: draft.start, end: draft.end },
  }
  if (draft.kind === 'traffic' && draft.headline.trim() !== '') body.headline = draft.headline.trim()
  if (draft.kind === 'whatsapp') body.welcomeMessage = draft.welcomeMessage.trim()
  if (draft.kind === 'lead_form') body.leadForm = { asksEmail: draft.asksEmail, asksOptIn: draft.asksOptIn }
  return body
}

/**
 * planSentence is the line under the budget fields and in the review: the server's total for a dated ad, or the budget per day for one with no end.
 * It only words what the server (the plan) and the store (the budget) gave; it works out nothing.
 */
export function planSentence(draft: Pick<NewAdDraft, 'budget' | 'noEnd'>, plan: AdBudgetPlan | null): string | null {
  if (plan !== null && !draft.noEnd) return `Até ${formatMoney(plan.total.cents, plan.total.currency)} em ${formatDays(plan.days)}`
  const cents = budgetCents(draft)
  if (draft.noEnd && cents !== null) return `${formatMoney(cents, 'BRL')} por dia, até você pausar ou encerrar`
  return null
}
