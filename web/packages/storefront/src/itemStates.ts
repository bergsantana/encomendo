import type { ClientItemState } from '@encomendo/api'

/**
 * itemStateWords are the client's words for an order item, by the state the
 * API sends (ADR 0033). Four words are all a client ever learns: never a
 * supplier, a date or a purchasing step.
 */
export const itemStateWords: Record<ClientItemState, string> = {
  waiting: 'A caminho',
  reserved: 'Separado para você',
  in_production: 'Em produção',
  ready: 'Pronto',
}
