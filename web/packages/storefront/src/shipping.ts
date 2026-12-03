import type { StoreShippingQuote } from '@encomendo/api'

/**
 * ShippingView is what "Calcular frete" shows: the CEP as typed, where the
 * asking stands and the server's options. Every price and day in it is the
 * server's (ADR 0038); the page never adds up a frete or works out a date.
 * A component reads this and emits what the client did; it never calls the API.
 */
export interface ShippingView {
  /** cep is the CEP as typed, with or without its dash. */
  cep: string
  loading: boolean
  /** cepError is "Confira o CEP: use 8 dígitos.", next to the field. */
  cepError: string | null
  /** error is the pt-BR sentence of a failed quote ("Não foi possível calcular o frete agora. Tente de novo."). */
  error: string | null
  /** result is the last answer for this cart and CEP, null before the first one. */
  result: StoreShippingQuote | null
  /** chosenId is the option the client picked, null when none. */
  chosenId: string | null
  /** notice is a short line about the choice ("O CEP mudou. Escolha o frete de novo."). */
  notice: string | null
  /** blocked says why a quote cannot be asked yet ("Escolha Cor da capa para calcular o frete."); the button waits. */
  blocked: string | null
}

/** correiosCepSearch is the Correios page where a client finds a CEP: "Não sei meu CEP". */
export const correiosCepSearch = 'https://buscacepinter.correios.com.br/app/endereco/index.php'

/** normalizeCep keeps the digits of a typed CEP: "69050-000" is "69050000". */
export function normalizeCep(text: string): string {
  return text.replace(/\D/g, '')
}

/** isCep says whether a typed CEP has the 8 digits the API takes. */
export function isCep(text: string): boolean {
  return normalizeCep(text).length === 8
}

/** cepErrorWords is the message next to the CEP field for a CEP that is not 8 digits. */
export const cepErrorWords = 'Confira o CEP: use 8 dígitos.'

/**
 * daysLine is the carrier's days in the client's words: "Chega em até 3 dias
 * úteis depois de enviado". The days count from the day the order leaves the
 * store, never from the order, and they never move "Pronto até" (ADR 0038).
 */
export function daysLine(days: number): string {
  if (days <= 0) return 'Chega no dia em que é enviado'
  return `Chega em até ${days} ${days === 1 ? 'dia útil' : 'dias úteis'} depois de enviado`
}
