import type { OpenPaymentAccountRequest } from '@encomendo/api'

import type { FieldCheck } from '../../../composables/useForm'
import { parseCents } from '../../../format'

/** DocumentKind is whether the account is a person (CPF) or a company (CNPJ). */
export type DocumentKind = 'cpf' | 'cnpj'

/** CompanyType is what Asaas asks of a CNPJ. */
export type CompanyType = 'MEI' | 'LIMITED' | 'INDIVIDUAL' | 'ASSOCIATION'

/** companyTypes are the choices of "Tipo de empresa", in the design document's words. */
export const companyTypes: readonly { value: CompanyType; label: string }[] = [
  { value: 'MEI', label: 'MEI' },
  { value: 'LIMITED', label: 'Limitada' },
  { value: 'INDIVIDUAL', label: 'Individual' },
  { value: 'ASSOCIATION', label: 'Associação' },
]

/** isCompanyType narrows what a select gave back to a company type. */
export function isCompanyType(value: string): value is CompanyType {
  return companyTypes.some((choice) => choice.value === value)
}

/** AccountDraft is the "Dados da conta" form as it is typed: every field text. */
export interface AccountDraft {
  name: string
  email: string
  documentKind: DocumentKind
  document: string
  /** birthDate is `YYYY-MM-DD` from the date field, for a CPF. */
  birthDate: string
  companyType: CompanyType | ''
  mobilePhone: string
  income: string
  postalCode: string
  street: string
  number: string
  complement: string
  district: string
}

/** emptyAccountDraft is the form before anything is typed. */
export function emptyAccountDraft(): AccountDraft {
  return {
    name: '',
    email: '',
    documentKind: 'cpf',
    document: '',
    birthDate: '',
    companyType: '',
    mobilePhone: '',
    income: '',
    postalCode: '',
    street: '',
    number: '',
    complement: '',
    district: '',
  }
}

const onlyDigits = (text: string): string => text.replace(/\D/g, '')

/**
 * isCpf says whether the digits are a CPF: eleven digits, not all the same,
 * with both check digits right. The server checks it again; this only spares
 * a trip for a typo.
 */
export function isCpf(text: string): boolean {
  const digits = onlyDigits(text)
  if (digits.length !== 11 || /^(\d)\1{10}$/.test(digits)) return false
  return [9, 10].every((length) => checkDigit(digits, length, length + 1) === Number(digits[length]))
}

function checkDigit(digits: string, length: number, firstWeight: number): number {
  let sum = 0
  for (let index = 0; index < length; index += 1) sum += Number(digits[index]) * (firstWeight - index)
  const rest = (sum * 10) % 11
  return rest === 10 ? 0 : rest
}

/** isCnpj says whether the digits are a CNPJ: fourteen digits, not all the same, with both check digits right. */
export function isCnpj(text: string): boolean {
  const digits = onlyDigits(text)
  if (digits.length !== 14 || /^(\d)\1{13}$/.test(digits)) return false
  const first = cnpjDigit(digits, 12, [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
  const second = cnpjDigit(digits, 13, [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
  return first === Number(digits[12]) && second === Number(digits[13])
}

function cnpjDigit(digits: string, length: number, weights: readonly number[]): number {
  let sum = 0
  for (let index = 0; index < length; index += 1) sum += Number(digits[index]) * (weights[index] ?? 0)
  const rest = sum % 11
  return rest < 2 ? 0 : 11 - rest
}

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/**
 * accountChecks are the checks run before the call, in the words of the
 * design document (Configurações › Pagamento, step 2); the API checks the
 * same rules again and says every failing field at once.
 */
export function accountChecks(draft: AccountDraft, accepted: boolean): FieldCheck[] {
  const person = draft.documentKind === 'cpf'
  const checks: FieldCheck[] = [
    ['terms', accepted ? 'accepted' : '', 'Leia e aceite os termos para continuar.'],
    ['name', draft.name.trim(), 'Informe o nome ou a razão social.', (name) => name.length >= 2 && name.length <= 200],
    ['email', draft.email.trim(), 'Informe um e-mail válido.', (email) => emailShape.test(email) && email.length <= 254],
    ['cpfCnpj', draft.document, person ? 'Confira o CPF.' : 'Confira o CNPJ.', person ? isCpf : isCnpj],
    ['mobilePhone', draft.mobilePhone, 'Informe o celular com DDD.', (phone) => onlyDigits(phone).length >= 10],
    ['incomeCents', draft.income.trim(), 'Informe a renda ou o faturamento mensal.', (income) => (parseCents(income) ?? 0) > 0],
    ['postalCode', draft.postalCode, 'Confira o CEP: use 8 dígitos.', (cep) => onlyDigits(cep).length === 8],
    ['street', draft.street.trim(), 'Informe a rua.'],
    ['number', draft.number.trim(), 'Informe o número.'],
  ]
  if (person) checks.push(['birthDate', draft.birthDate, 'Informe a data de nascimento.', (day) => /^\d{4}-\d{2}-\d{2}$/.test(day)])
  else checks.push(['companyType', draft.companyType, 'Escolha o tipo de empresa.'])
  return checks
}

/**
 * toOpenRequest builds the body of "Criar conta no Asaas" with the terms
 * version the owner accepted. Digits go as digits; the CPF or CNPJ goes only
 * to the API, which hands it to Asaas and keeps no copy. The checks must have
 * passed, so the income reads as an amount.
 */
export function toOpenRequest(draft: AccountDraft, terms: number): OpenPaymentAccountRequest {
  const person = draft.documentKind === 'cpf'
  return {
    terms,
    name: draft.name.trim(),
    email: draft.email.trim(),
    cpfCnpj: onlyDigits(draft.document),
    birthDate: person ? draft.birthDate : null,
    companyType: person || draft.companyType === '' ? null : draft.companyType,
    mobilePhone: onlyDigits(draft.mobilePhone),
    incomeCents: parseCents(draft.income) ?? 0,
    street: draft.street.trim(),
    number: draft.number.trim(),
    complement: draft.complement.trim(),
    district: draft.district.trim(),
    postalCode: onlyDigits(draft.postalCode),
  }
}
