/**
 * The payer's two fields on the payment step: "Nome de quem paga" and "CPF de
 * quem paga". The checks only save a round trip; the server and Asaas decide
 * (docs/api/openapi.yaml, StorePayerRequest). The CPF is held by the form
 * that typed it and is never kept anywhere else (ADR 0039 section 11).
 */

/** PayerErrors are the messages next to the two fields; a field with no entry is fine. */
export interface PayerErrors {
  name?: string
  cpf?: string
}

/** maskCpf shows typed digits as "123.456.789-09", dropping anything that is not a digit and anything past eleven. */
export function maskCpf(text: string): string {
  const digits = text.replace(/\D/g, '').slice(0, 11)
  const parts = [digits.slice(0, 3), digits.slice(3, 6), digits.slice(6, 9)].filter((part) => part !== '')
  const head = parts.join('.')
  return digits.length > 9 ? `${head}-${digits.slice(9)}` : head
}

/** digitsOf is the CPF without its mask, which is what the API takes. */
export function digitsOf(text: string): string {
  return text.replace(/\D/g, '')
}

function checkDigit(digits: number[], length: number): number {
  const sum = digits.slice(0, length).reduce((total, digit, index) => total + digit * (length + 1 - index), 0)
  const rest = (sum * 10) % 11
  return rest === 10 ? 0 : rest
}

/** isValidCpf is the CPF check-digit rule; a sequence of one repeated digit is refused. */
export function isValidCpf(text: string): boolean {
  const digits = digitsOf(text)
  if (digits.length !== 11 || /^(\d)\1{10}$/.test(digits)) return false
  const numbers = [...digits].map(Number)
  return checkDigit(numbers, 9) === numbers[9] && checkDigit(numbers, 10) === numbers[10]
}

/** payerErrors checks the two fields in the words of the product's payment step. */
export function payerErrors(name: string, cpf: string): PayerErrors {
  const errors: PayerErrors = {}
  if (name.trim().length < 2) errors.name = 'Informe o nome de quem paga.'
  if (!isValidCpf(cpf)) errors.cpf = 'Confira o CPF.'
  return errors
}
