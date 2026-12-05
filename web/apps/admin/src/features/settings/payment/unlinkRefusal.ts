import type { PaymentOpenItem } from '@encomendo/api'

type Kind = PaymentOpenItem['kind']

/** OpenItemLine is one line of the refusal of "Desvincular conta do Asaas". */
export interface OpenItemLine {
  kind: Kind
  text: string
}

/**
 * wordings are the design document's lines ("Desvincular conta do Asaas",
 * ADR 0047; `store_balances`, ADR 0048) in the order the refusal lists them: the singular and the plural
 * of each kind. `webhook_events` has no number: the wait is the point.
 */
const wordings: Record<Kind, { one: string; many: string } | { fixed: string }> = {
  open_charges: { one: 'cobrança aberta', many: 'cobranças abertas' },
  pending_payments: { one: 'pagamento em andamento (Pix gerado ou cartão em análise)', many: 'pagamentos em andamento (Pix gerado ou cartão em análise)' },
  to_refund: { one: 'pagamento a devolver', many: 'pagamentos a devolver' },
  contested: { one: 'pagamento contestado no cartão', many: 'pagamentos contestados no cartão' },
  refunds_in_progress: { one: 'devolução em andamento no Asaas', many: 'devoluções em andamento no Asaas' },
  awaiting_checkout: { one: 'pedido aguardando pagamento', many: 'pedidos aguardando pagamento' },
  store_balances: { one: 'pedido da loja com saldo a receber', many: 'pedidos da loja com saldo a receber' },
  webhook_events: { fixed: 'Avisos do Asaas ainda em processamento. Tente de novo em alguns minutos.' },
}

const order = Object.keys(wordings) as Kind[]

/**
 * openItemLines words what keeps the account in use, one line per kind the API
 * counted above zero, in the document's fixed order whatever order the
 * server sent. A kind this screen does not know is left out rather than
 * guessed at.
 */
export function openItemLines(items: readonly PaymentOpenItem[]): OpenItemLine[] {
  return order.flatMap((kind) => {
    const found = items.find((item) => item.kind === kind)
    if (found === undefined || found.count <= 0) return []
    const wording = wordings[kind]
    if ('fixed' in wording) return [{ kind, text: wording.fixed }]
    return [{ kind, text: `${found.count} ${found.count === 1 ? wording.one : wording.many}` }]
  })
}
