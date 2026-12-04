/**
 * The client's CPF or CNPJ (ADR 0042): what is typed, the check, the mask and
 * the words of the errors. These checks only save a round trip; the server
 * decides and its message replaces ours. The CNPJ may carry letters in its
 * first twelve characters (IN RFB 2229/2024), so a CNPJ is never treated as a
 * number anywhere.
 */

/** DocumentKind is which document the person chose to give: "CPF" or "CNPJ". */
export type DocumentKind = 'cpf' | 'cnpj'

/** DocumentDraft is the field as it is edited: the kind, and the characters as typed, with the mask of the kind. */
export interface DocumentDraft {
  kind: DocumentKind
  value: string
}

/** emptyDocument is the field before anything is typed: CPF chosen, nothing written. */
export function emptyDocument(): DocumentDraft {
  return { kind: 'cpf', value: '' }
}

/** documentKindName is the word the person reads for a kind: "CPF" or "CNPJ". */
export function documentKindName(kind: DocumentKind): string {
  return kind === 'cpf' ? 'CPF' : 'CNPJ'
}

/** documentCharacters is a typed document without punctuation or spaces, upper-cased: what the API takes. */
export function documentCharacters(text: string): string {
  return text.toUpperCase().replace(/[^0-9A-Z]/g, '')
}

function checkDigit(values: number[], weights: number[]): number {
  const sum = values.reduce((total, value, index) => total + value * (weights[index] ?? 0), 0)
  const rest = sum % 11
  return rest < 2 ? 0 : 11 - rest
}

/** isValidCpf is the CPF check-digit rule over 11 digits; a sequence of one repeated digit is refused. */
export function isValidCpf(text: string): boolean {
  const digits = documentCharacters(text)
  if (!/^\d{11}$/.test(digits) || /^(\d)\1{10}$/.test(digits)) return false
  const numbers = [...digits].map(Number)
  const first = checkDigit(numbers.slice(0, 9), [10, 9, 8, 7, 6, 5, 4, 3, 2])
  const second = checkDigit(numbers.slice(0, 10), [11, 10, 9, 8, 7, 6, 5, 4, 3, 2])
  return first === numbers[9] && second === numbers[10]
}

/** cnpjValue is a CNPJ character's value for the check: its ASCII code less 48, so "0" to "9" are 0 to 9 and "A" is 17. */
function cnpjValue(character: string): number {
  return character.charCodeAt(0) - 48
}

/**
 * isValidCnpj is the CNPJ rule: twelve digits or capital letters then two
 * check digits, each computed with the weights 2 to 9 repeating from the right
 * and mod 11. A CNPJ made of one repeated character is refused.
 */
export function isValidCnpj(text: string): boolean {
  const characters = documentCharacters(text)
  if (!/^[0-9A-Z]{12}\d{2}$/.test(characters) || /^(.)\1{13}$/.test(characters)) return false
  const values = [...characters].map(cnpjValue)
  const first = checkDigit(values.slice(0, 12), [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
  const second = checkDigit(values.slice(0, 13), [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
  return first === values[12] && second === values[13]
}

/** maskCpf shows typed digits as "123.456.789-09", dropping anything that is not a digit and anything past eleven. */
export function maskCpf(text: string): string {
  const digits = text.replace(/\D/g, '').slice(0, 11)
  const head = [digits.slice(0, 3), digits.slice(3, 6), digits.slice(6, 9)].filter((part) => part !== '').join('.')
  return digits.length > 9 ? `${head}-${digits.slice(9)}` : head
}

/**
 * maskCnpj shows typed characters as "12.ABC.345/01DE-35": letters are
 * upper-cased, the first twelve may be letters or digits, and the two check
 * digits are digits only.
 */
export function maskCnpj(text: string): string {
  const characters = documentCharacters(text)
  const body = characters.slice(0, 12)
  const checks = characters.slice(12).replace(/\D/g, '').slice(0, 2)
  const head = [body.slice(0, 2), body.slice(2, 5), body.slice(5, 8)].filter((part) => part !== '').join('.')
  const withBranch = body.length > 8 ? `${head}/${body.slice(8)}` : head
  return checks === '' ? withBranch : `${withBranch}-${checks}`
}

/** maskDocument masks typed characters for a kind. */
export function maskDocument(kind: DocumentKind, text: string): string {
  return kind === 'cpf' ? maskCpf(text) : maskCnpj(text)
}

/** formatDocument shows a whole document, as the API gives it without punctuation, in its mask. */
export function formatDocument(kind: DocumentKind, characters: string): string {
  return maskDocument(kind, characters)
}

/** documentLine is "CPF 123.456.789-09" or "CNPJ 12.ABC.345/01DE-35": the whole value when there is one, otherwise the masked one the API gave. */
export function documentLine(document: { kind: DocumentKind; masked: string; value?: string }): string {
  const shown = document.value === undefined ? document.masked : formatDocument(document.kind, document.value)
  return `${documentKindName(document.kind)} ${shown}`
}

/** isValidDocument is the check of the chosen kind. */
export function isValidDocument(kind: DocumentKind, text: string): boolean {
  return kind === 'cpf' ? isValidCpf(text) : isValidCnpj(text)
}

/**
 * documentError is the pt-BR message next to the field, or null when the
 * document passes: "Informe o CPF ou o CNPJ." for an empty one, "Confira o
 * CPF." or "Confira o CNPJ." for one that fails its check.
 */
export function documentError(draft: DocumentDraft): string | null {
  if (documentCharacters(draft.value) === '') return 'Informe o CPF ou o CNPJ.'
  return isValidDocument(draft.kind, draft.value) ? null : `Confira o ${documentKindName(draft.kind)}.`
}

/** documentInput is the field as the API takes it (`DocumentInput`): the kind and the characters without punctuation. */
export function documentInput(draft: DocumentDraft): { kind: DocumentKind; value: string } {
  return { kind: draft.kind, value: documentCharacters(draft.value) }
}

/** documentDraftOf fills the field from a stored document: its whole value when the API gave it, otherwise an empty one of the same kind. */
export function documentDraftOf(document: { kind: DocumentKind; value?: string } | undefined): DocumentDraft {
  if (document === undefined) return emptyDocument()
  return { kind: document.kind, value: document.value === undefined ? '' : formatDocument(document.kind, document.value) }
}
