import type { StoreAddressInput, UF } from '@encomendo/api'
import { type DocumentDraft, documentError, documentInput, emptyDocument } from '@encomendo/ui'

import { isWhatsappNumber, whatsappDigits } from '../../phone'
import type { Handover, PlaceInput } from '../../stores/cart'

/** Draft is the Finalizar form as it is typed: the WhatsApp number as written, the CEP with or without its dash. */
export interface Draft {
  name: string
  phone: string
  /** document is the client's CPF or CNPJ, required (ADR 0042). It is never shown back once the order is placed. */
  document: DocumentDraft
  email: string
  note: string
  cep: string
  street: string
  number: string
  complement: string
  district: string
  city: string
  /** state is '' until a UF is chosen. */
  state: UF | ''
}

/** ufs are the 27 states the address form offers. */
export const ufs: readonly UF[] = [
  'AC', 'AL', 'AP', 'AM', 'BA', 'CE', 'DF', 'ES', 'GO', 'MA', 'MT', 'MS', 'MG', 'PA', 'PB', 'PR', 'PE', 'PI', 'RJ', 'RN', 'RS', 'RO', 'RR', 'SC', 'SP', 'SE', 'TO',
]

/** isUF narrows what a select gave back to a state code. */
export function isUF(value: string): value is UF {
  return (ufs as readonly string[]).includes(value)
}

/** emptyDraft is the form before anything is typed. */
export function emptyDraft(): Draft {
  return { name: '', phone: '', document: emptyDocument(), email: '', note: '', cep: '', street: '', number: '', complement: '', district: '', city: '', state: '' }
}

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/**
 * checkoutErrors are the checks run before the call, in the words of the
 * design document (Finalizar, Errors); the API checks the same rules again
 * and its field messages replace these. The key is the field's name in the
 * form: "name", "phone", "document", "email", "note" and "address.cep" and so on. The
 * address is only checked for a delivery.
 */
export function checkoutErrors(draft: Draft, handover: Handover, askEmail: boolean): Record<string, string> {
  const errors: Record<string, string> = {}
  const check = (field: string, wrong: boolean, message: string): void => {
    if (wrong) errors[field] ??= message
  }
  const name = draft.name.trim()
  check('name', name === '', 'Informe seu nome.')
  check('name', name.length > 120, 'Use um nome de até 120 caracteres.')
  check('phone', draft.phone.trim() === '', 'Informe seu WhatsApp.')
  check('phone', draft.phone.trim() !== '' && !isWhatsappNumber(draft.phone), 'Confira o número: use DDD e 8 ou 9 dígitos.')
  const documentMessage = documentError(draft.document)
  check('document', documentMessage !== null, documentMessage ?? '')
  check('email', askEmail && draft.email.trim() !== '' && !emailShape.test(draft.email.trim()), 'Confira o e-mail.')
  check('note', draft.note.length > 500, 'Use uma observação de até 500 caracteres.')
  if (handover === 'delivery') addressErrors(draft, check)
  return errors
}

function addressErrors(draft: Draft, check: (field: string, wrong: boolean, message: string) => void): void {
  // Limits are those of AddressInput in docs/api/openapi.yaml; the words are Clientes' (design document, Milestone 4 screens).
  check('address.cep', draft.cep.replace(/\D/g, '').length !== 8, 'Confira o CEP: use 8 dígitos.')
  check('address.street', draft.street.trim() === '', 'Informe a rua.')
  check('address.street', draft.street.trim().length > 200, 'Use uma rua de até 200 caracteres.')
  check('address.number', draft.number.trim().length > 20, 'Use um número de até 20 caracteres.')
  check('address.complement', draft.complement.trim().length > 100, 'Use um complemento de até 100 caracteres.')
  check('address.district', draft.district.trim().length > 100, 'Use um bairro de até 100 caracteres.')
  check('address.city', draft.city.trim() === '', 'Informe a cidade.')
  check('address.city', draft.city.trim().length > 100, 'Use uma cidade de até 100 caracteres.')
  check('address.state', draft.state === '', 'Escolha a UF.')
}

/** toAddressInput builds the API's address, with the CEP as digits; the checks must have passed, so a state is chosen. */
function toAddressInput(draft: Draft): StoreAddressInput {
  if (draft.state === '') throw new Error('an address without a state passed its checks')
  return {
    cep: draft.cep.replace(/\D/g, ''),
    street: draft.street.trim(),
    number: draft.number.trim(),
    complement: draft.complement.trim(),
    district: draft.district.trim(),
    city: draft.city.trim(),
    state: draft.state,
  }
}

/**
 * toPlaceInput builds what the cart sends: the WhatsApp number as digits, an
 * empty e-mail or note left out, the address only for a delivery, and the
 * honeypot only when something is in it.
 */
export function toPlaceInput(draft: Draft, handover: Handover, email: string, website: string): PlaceInput {
  const note = draft.note.trim()
  return {
    contact: {
      name: draft.name.trim(),
      phone: whatsappDigits(draft.phone),
      document: documentInput(draft.document),
      ...(email === '' ? {} : { email }),
      ...(note === '' ? {} : { note }),
    },
    ...(handover === 'delivery' ? { address: toAddressInput(draft) } : {}),
    ...(website === '' ? {} : { website }),
  }
}
