import type { SaveShippingSettingsRequest, ShippingOrigin } from '@encomendo/api'

import type { FieldCheck } from '../../../composables/useForm'
import { isWhatsappNumber } from '../../../phone'
import { isUF, ufs } from '../../clientes/customerForm'
import { isCnpj, isCpf } from '../../../validators'

export { isUF, ufs }

/**
 * OriginDraft is "Endereço de envio" as it is typed: the label's sender and
 * the point the frete starts from (ADR 0038). Every field is text.
 */
export interface OriginDraft {
  name: string
  /** document is a CPF or CNPJ, with or without punctuation. */
  document: string
  phone: string
  email: string
  postalCode: string
  street: string
  number: string
  complement: string
  district: string
  city: string
  /** state is '' until a UF is chosen. */
  state: string
}

/** ShippingDraft is the whole "Endereço de envio" form: the sender and "Declarar o valor dos produtos". */
export interface ShippingDraft {
  origin: OriginDraft
  declareValue: boolean
}

/** emptyOrigin is the sender before anything is typed. */
export function emptyOrigin(): OriginDraft {
  return { name: '', document: '', phone: '', email: '', postalCode: '', street: '', number: '', complement: '', district: '', city: '', state: '' }
}

/** draftFromSettings fills the form from what the API sent; a store that never saved starts blank with "Declarar o valor" on. */
export function draftFromSettings(origin: ShippingOrigin | null | undefined, declareValue: boolean): ShippingDraft {
  if (origin === null || origin === undefined) return { origin: emptyOrigin(), declareValue }
  return {
    origin: {
      name: origin.name,
      document: origin.document,
      phone: origin.phone,
      email: origin.email,
      postalCode: origin.postalCode,
      street: origin.street,
      number: origin.number,
      complement: origin.complement ?? '',
      district: origin.district,
      city: origin.city,
      state: origin.state,
    },
    declareValue,
  }
}

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const digits = (text: string): string => text.replace(/\D/g, '')
const within = (max: number) => (text: string) => text.length <= max

/** isBlankOrigin says whether nothing of the sender is typed: saving then clears the origin and keeps the rest. */
export function isBlankOrigin(origin: OriginDraft): boolean {
  return Object.values(origin).every((text) => text.trim() === '')
}

/**
 * originChecks are the checks run before the call, in the design document's
 * words. A blank sender passes (it clears the origin); the API checks the
 * same rules again and names a field `origin.<field>`.
 */
export function originChecks(draft: OriginDraft): FieldCheck[] {
  if (isBlankOrigin(draft)) return []
  return [
    ['name', draft.name.trim(), 'Informe o nome de quem envia.'],
    ['name', draft.name.trim(), 'Use um nome de até 100 caracteres.', within(100)],
    ['document', draft.document, 'Confira o CPF ou CNPJ.', (text) => isCpf(text) || isCnpj(text)],
    ['phone', draft.phone, 'Confira o telefone: use DDD e 8 ou 9 dígitos.', isWhatsappNumber],
    ['email', draft.email.trim(), 'Confira o e-mail.', (text) => emailShape.test(text) && text.length <= 254],
    ['postalCode', draft.postalCode, 'Confira o CEP: use 8 dígitos.', (text) => digits(text).length === 8],
    ['street', draft.street.trim(), 'Informe a rua.'],
    ['street', draft.street.trim(), 'Use uma rua de até 200 caracteres.', within(200)],
    ['number', draft.number.trim(), 'Informe o número (ou S/N).'],
    ['number', draft.number.trim(), 'Use um número de até 20 caracteres.', within(20)],
    ['complement', draft.complement.trim(), 'Use um complemento de até 100 caracteres.', within(100)],
    ['district', draft.district.trim(), 'Informe o bairro.'],
    ['district', draft.district.trim(), 'Use um bairro de até 100 caracteres.', within(100)],
    ['city', draft.city.trim(), 'Informe a cidade.'],
    ['city', draft.city.trim(), 'Use uma cidade de até 100 caracteres.', within(100)],
    ['state', draft.state, 'Escolha a UF.'],
  ]
}

/**
 * toSettingsRequest builds the body of "Salvar": the origin with its document
 * and phone as digits, or null when the sender was left blank, and the
 * switch, with the settings' version.
 */
export function toSettingsRequest(draft: ShippingDraft, version: number): SaveShippingSettingsRequest {
  const origin = draft.origin
  return {
    origin: isBlankOrigin(origin)
      ? null
      : {
          name: origin.name.trim(),
          document: digits(origin.document),
          phone: digits(origin.phone),
          email: origin.email.trim(),
          postalCode: digits(origin.postalCode),
          street: origin.street.trim(),
          number: origin.number.trim(),
          ...(origin.complement.trim() === '' ? {} : { complement: origin.complement.trim() }),
          district: origin.district.trim(),
          city: origin.city.trim(),
          state: origin.state,
        },
    declareValue: draft.declareValue,
    version,
  }
}

/** originField maps a field name the API reports (`origin.postalCode`) to the form input's key; other names are kept. */
export function originField(apiField: string): string {
  return apiField.replace(/^origin\./, '')
}
