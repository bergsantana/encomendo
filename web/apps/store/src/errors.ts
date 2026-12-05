import type { ApiError } from '@encomendo/api'

/**
 * storeErrorMessage turns a failed call into pt-BR text for the client. `byCode`
 * holds the screen's own wording for the codes it expects; anything else gets a
 * general message or the pt-BR title the API sent (docs/product/design-document.md,
 * Account and store screens). It never shows more than the API's closed problem carries.
 */
export function storeErrorMessage(error: ApiError, byCode: Partial<Record<string, string>> = {}): string {
  const own = byCode[error.code]
  if (own !== undefined) return own
  if (error.status === 0) return 'Sem conexão com o servidor. Confira a internet e tente de novo.'
  if (error.code === 'rate_limited') return `Muitas tentativas. Tente de novo em ${waitFor(error.retryAfterSeconds)}.`
  if (error.status >= 500) return 'O servidor não respondeu. Tente de novo em instantes.'
  return error.title
}

/** waitFor words a Retry-After wait: "30 segundos", "2 minutos". A minute is the guess when none came. */
export function waitFor(seconds = 60): string {
  if (seconds < 60) return seconds === 1 ? '1 segundo' : `${seconds} segundos`
  const minutes = Math.ceil(seconds / 60)
  return minutes === 1 ? '1 minuto' : `${minutes} minutos`
}

/**
 * notTakingOrdersWords is what the page says while the store takes no order
 * through the site: its Asaas account is not approved, or online payment is
 * off (ADR 0048). It is also the sentence of the server's
 * `409 store_not_taking_orders`.
 */
export const notTakingOrdersWords = 'Esta loja ainda não recebe pedidos pelo site.'
