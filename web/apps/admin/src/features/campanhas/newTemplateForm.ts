import type { NewMessageTemplateRequest } from '@encomendo/api'

import type { FieldCheck } from '../../composables/useForm'

/** limits are the lengths of "Novo modelo": the name, the message and the button's text. */
export const limits = { name: 60, body: 1024, button: 25 } as const

/** firstName is the placeholder the server fills with the person's first name. */
export const firstName = '{{1}}'

/** sampleName is the name Meta's sample and the form's preview use in place of {{1}}. */
export const sampleName = 'Maria'

/** footer is the fixed last line of every message (ADR 0043): a way to stop. */
export const footer = 'Para não receber mais, responda Parar.'

/** ButtonKind is where the optional button leads: '' is "Sem botão". */
export type ButtonKind = '' | 'page' | 'kit' | 'item' | 'build'

/** buttonChoices are the options of "Botão (opcional)" in the order the form offers them. */
export const buttonChoices: readonly { value: ButtonKind; label: string }[] = [
  { value: '', label: 'Sem botão' },
  { value: 'page', label: 'Página da loja' },
  { value: 'kit', label: 'Um kit' },
  { value: 'item', label: 'Um item' },
  { value: 'build', label: 'Monte o seu' },
]

/** defaultButtonLabel is what "Texto do botão" starts with. */
export const defaultButtonLabel = 'Ver na loja'

/** TemplateDraft is "Novo modelo" as it is typed. */
export interface TemplateDraft {
  name: string
  body: string
  buttonKind: ButtonKind
  buttonLabel: string
  /** target is the kit or item the button opens, once chosen. */
  target: { id: string; name: string } | null
}

/** emptyTemplateDraft is the form before anything is typed. */
export function emptyTemplateDraft(): TemplateDraft {
  return { name: '', body: '', buttonKind: '', buttonLabel: defaultButtonLabel, target: null }
}

/** brace finds every double-braced word of a message, such as "{{1}}" or "{{nome}}". */
const braces = /\{\{[^{}]*\}\}/g

/** bodyProblem is the first rule a message breaks, in the words of the design document, or null. The server checks the same rules again. */
export function bodyProblem(body: string): string | null {
  const text = body.trim()
  if (text === '') return 'Escreva a mensagem.'
  if (text.length > limits.body) return 'A mensagem é longa demais.'
  const found = text.match(braces) ?? []
  if (found.some((word) => word !== firstName)) return 'Só {{1}}, o primeiro nome, pode ficar entre chaves duplas.'
  if (found.length > 1) return 'Use {{1}}, o primeiro nome, uma vez só.'
  if (text.startsWith(firstName) || text.endsWith(firstName)) return 'A mensagem não pode começar nem terminar com {{1}}.'
  return null
}

/** usesFirstName says whether the message holds {{1}}, so people with no known first name will be left out of a campaign. */
export function usesFirstName(body: string): boolean {
  return body.includes(firstName)
}

/** preview is the message as "Maria" reads it ("Como a pessoa vê"). */
export function preview(body: string): string {
  return body.replaceAll(firstName, sampleName)
}

/** templateChecks are the checks run before "Enviar para análise" calls the API; the names are the request's field paths. */
export function templateChecks(draft: TemplateDraft): FieldCheck[] {
  const name = draft.name.trim()
  const checks: FieldCheck[] = [
    ['name', name, 'Dê um nome ao modelo.'],
    ['name', name, 'O nome é longo demais.', (value) => value.length <= limits.name],
    ['body', draft.body, bodyProblem(draft.body) ?? '', () => bodyProblem(draft.body) === null],
  ]
  if (draft.buttonKind === '') return checks
  const label = draft.buttonLabel.trim()
  checks.push(['button.label', label, 'Escreva o texto do botão.'], ['button.label', label, 'O texto do botão tem até 25 letras.', (value) => [...value].length <= limits.button])
  if (draft.buttonKind === 'kit') checks.push(['button.target', draft.target?.id ?? '', 'Escolha o kit.'])
  if (draft.buttonKind === 'item') checks.push(['button.target', draft.target?.id ?? '', 'Escolha o item.'])
  return checks
}

/** toTemplateRequest builds the body of "Novo modelo" from a draft that passed its checks. */
export function toTemplateRequest(draft: TemplateDraft): NewMessageTemplateRequest {
  const request: NewMessageTemplateRequest = { name: draft.name.trim(), body: draft.body.trim() }
  if (draft.buttonKind === '') return request
  const needsId = draft.buttonKind === 'kit' || draft.buttonKind === 'item'
  const id = draft.target?.id
  return { ...request, button: { label: draft.buttonLabel.trim(), target: needsId && id !== undefined ? { kind: draft.buttonKind, id } : { kind: draft.buttonKind } } }
}
