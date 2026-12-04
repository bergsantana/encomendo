// Document checks shared by the screens that ask for a CPF or CNPJ (payment
// account, shipping sender, label recipient). The server checks them again.
import { isValidCpf } from '@encomendo/ui'

const onlyDigits = (text: string): string => text.replace(/\D/g, '')

/**
 * isCpf says whether the text is a CPF: eleven digits, not all the same, with
 * both check digits right. The rule lives in `@encomendo/ui`, shared with the
 * store page; the server checks it again, so this only spares a trip for a typo.
 */
export const isCpf = isValidCpf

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
