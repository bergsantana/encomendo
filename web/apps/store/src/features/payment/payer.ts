/**
 * The payer's two fields on the payment step: "Nome de quem paga" and "CPF de
 * quem paga". The checks only save a round trip; the server and Asaas decide
 * (docs/api/openapi.yaml, StorePayerRequest). The CPF is held by the form
 * that typed it and is never kept anywhere else (ADR 0039 section 11). When
 * the order keeps the client's own document, the payer may use it instead and
 * type none (ADR 0042). The CPF check and mask are shared with Finalizar, in
 * `@encomendo/ui`.
 */
import { isValidCpf } from '@encomendo/ui'

/** PayerErrors are the messages next to the two fields; a field with no entry is fine. */
export interface PayerErrors {
  name?: string
  cpf?: string
}

/** digitsOf is the CPF without its mask, which is what the API takes. */
export function digitsOf(text: string): string {
  return text.replace(/\D/g, '')
}

/** payerErrors checks the two fields in the words of the product's payment step; the CPF is skipped when the order's own document is used. */
export function payerErrors(name: string, cpf: string, useOrderDocument = false): PayerErrors {
  const errors: PayerErrors = {}
  if (name.trim().length < 2) errors.name = 'Informe o nome de quem paga.'
  if (!useOrderDocument && !isValidCpf(cpf)) errors.cpf = 'Confira o CPF.'
  return errors
}
