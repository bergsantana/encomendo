import type { HistoryEntry, Order } from '@encomendo/api'

import { formatCivilDate, formatMoney } from '../../format'
import { paymentMethodLabel } from '../../paymentLabels'
import { itemStatusLabel } from './labels'

/**
 * historyText writes one history entry as "{quem} {o quê}", such as "Ana
 * moveu para Em montagem" or "Ana registrou o sinal de R$ 300,00 (Pix)". The
 * status words in it are the ones the entry carries from the order's own
 * workflow. An entry with no author (something the system did) starts with
 * "O sistema". Item moves find the item's sourcing mode in the order, since
 * the entry has none. The moves of a bought item that Compras and Receber
 * itens make read as the design document's Histórico does ("Ana enviou {item}
 * ao fornecedor (C-0012)", "Ana recebeu {item} com defeito: {nota}").
 *
 * A payment Asaas made reads "(Pix, Asaas)" or "(Cartão de crédito, Asaas,
 * 3x)", from the entry's own `online` and `installments` (ADR 0039). The
 * milestone 10 kinds have the system's words: "Pedido sem sinal: liberado
 * pelo sistema" and "O sistema registrou a devolução de {valor} (Asaas)".
 * The entries of "Pagar ao fazer o pedido" (ADR 0046, `checkout: true`) have
 * their own words: the order made with the payment at checkout, the system's
 * cancel for lack of payment, the owner's "liberou o pedido sem o pagamento"
 * and the system's refund of a payment that came after the cancel.
 *
 * A `carrier_posted` or `carrier_delivered` entry carries no status (the
 * order did not move), so "mas o pedido ainda está em {status}" takes the
 * order's current one, given as `currentStatus`.
 *
 * The system's `status` entry with a carrier (ADR 0038, ADR 0041) says what the
 * carrier did from its `carrierEvent`: `delivered` reads "entregue", `posted`
 * or none (an older entry) reads "postado". A hand-over an owner or admin confirmed
 * with no delivered event says so (`withoutTracking`).
 */
export function historyText(entry: HistoryEntry, items: Order['items'], currentStatus = ''): string {
  const who = entry.by?.name ?? 'O sistema'
  const money = entry.amount === undefined ? '' : formatMoney(entry.amount.cents, entry.amount.currency)
  switch (entry.kind) {
    case 'created':
      if (entry.origin === 'store') return entry.checkout === true ? 'Pedido feito pela página da loja, com pagamento ao fazer o pedido' : 'Pedido feito pela página da loja'
      return `${who} criou o pedido`
    case 'client_linked':
      return 'O cliente adicionou o pedido à conta dele'
    case 'client_unlinked':
      return `${who} desvinculou o pedido da conta do cliente`
    case 'client_deleted':
      return 'O cliente excluiu a conta'
    case 'measurement_stopped':
      return `${who} parou a medição dos anúncios`
    case 'status':
      if (entry.withoutTracking === true) return `${who} marcou como entregue sem a confirmação do rastreio`
      if ((entry.by ?? null) === null && entry.carrier !== undefined) return `${who} moveu para ${entry.to?.label ?? ''}: ${carrierDid(entry)} pela transportadora${carrierSuffix(entry)}`.trim()
      return `${who} moveu para ${entry.to?.label ?? ''}`.trim()
    case 'item':
      return purchasingMove(who, entry, items) ?? boardOrStockMove(who, entry, items) ?? `${who} marcou ${entry.itemName ?? 'um item'}${itemMove(entry, items)}`
    case 'backup_supplier':
      return `${who} usou o fornecedor reserva em ${entry.itemName ?? 'um item'}`
    case 'payment':
      return `${who} registrou ${entry.paymentKind === 'deposit' ? 'o sinal' : 'o saldo'} de ${money}${paymentForm(entry)}`
    case 'payment_voided':
      return `${who} anulou o pagamento de ${money}${entry.reason ? `: ${entry.reason}` : ''}`
    case 'released':
      return `${who} liberou o pedido sem ${entry.checkout === true ? 'o pagamento' : 'o sinal'}`
    case 'date':
      return `${who} alterou a entrega de ${entry.oldDate === undefined ? '' : formatCivilDate(entry.oldDate)} para ${entry.newDate === undefined ? '' : formatCivilDate(entry.newDate)}${entry.reason ? `. Motivo: ${entry.reason}` : ''}`
    case 'changed':
      return `${who} alterou o pedido${entry.customerApproved === true ? ' (cliente aprovou)' : ''}`
    case 'tracking_link':
      return `${who} enviou o link de acompanhamento`
    case 'cancelled':
      if (entry.checkout === true && entry.by == null) return 'O sistema cancelou o pedido: não foi pago em 24 horas.'
      return `${who} cancelou${entry.reason ? `: ${entry.reason}` : ''}`
    case 'released_no_deposit':
      return 'Pedido sem sinal: liberado pelo sistema'
    case 'payment_refunded':
      if (entry.checkout === true) return `O sistema devolveu o pagamento de ${money}${paymentForm(entry)}, feito depois do cancelamento`
      return `O sistema registrou a devolução de ${money} (Asaas)`
    case 'tracking_code':
      return `${who} informou o código de rastreio ${entry.trackingCode ?? ''} (${entry.carrierName ?? ''})`
    case 'carrier_posted':
      return `Postado pela transportadora${carrierSuffix(entry)}, mas o pedido ainda está em ${currentStatus}`.trim()
    case 'carrier_delivered':
      return `Entregue pela transportadora${carrierSuffix(entry)}, mas o pedido ainda está em ${currentStatus}`.trim()
    case 'promised_date':
      return `${who} informou o prazo do fornecedor de ${entry.itemName ?? 'um item'}: ${entry.newDate === undefined ? '' : formatCivilDate(entry.newDate)}`
    default:
      return stockOrProduction(who, entry, entry.kind)
  }
}

/**
 * carrierDid is what the carrier did for the system to move the order, from
 * the entry's `carrierEvent` (ADR 0041). An entry with none is one written
 * before `carrierEvent` existed, when only a post moved an order: posted.
 */
function carrierDid(entry: HistoryEntry): string {
  return entry.carrierEvent === 'delivered' ? 'entregue' : 'postado'
}

/** carrierSuffix is " (Correios AA123456789BR)", the carrier and code the entry carries, or nothing when it has none. */
function carrierSuffix(entry: HistoryEntry): string {
  const text = [entry.carrierName, entry.trackingCode].filter((part) => part !== undefined && part !== '').join(' ')
  return text === '' ? '' : ` (${text})`
}

/**
 * paymentForm is " (Pix)" for a payment recorded by hand, and for one Asaas made
 * " (Pix, Asaas)" or " (Cartão de crédito, Asaas, 3x)": the number of
 * installments only when the card was in more than one.
 */
function paymentForm(entry: HistoryEntry): string {
  if (entry.paymentMethod === undefined) return ''
  const label = paymentMethodLabel(entry.paymentMethod)
  if (entry.online !== true) return ` (${label})`
  const installments = entry.installments !== undefined && entry.installments > 1 ? `, ${entry.installments}x` : ''
  return ` (${label}, Asaas${installments})`
}

/** M6Kind is a history kind milestone 6 added (ADR 0032). */
type M6Kind = 'stock_reserved' | 'out_of_stock' | 'stock_defect' | 'production_stage' | 'alert'

/**
 * stockOrProduction words the milestone 6 entries (ADR 0032): what the stock
 * gave an item when its order was released, a defective unit from stock, a
 * move between production stages, and the daily check's alerts. The last
 * two are staff wording; the client never reads the history.
 */
function stockOrProduction(who: string, entry: HistoryEntry, kind: M6Kind): string {
  const item = entry.itemName ?? 'um item'
  switch (kind) {
    case 'stock_reserved':
      return `${who} reservou ${item} do estoque`
    case 'out_of_stock':
      return `${who} não achou estoque para ${item}`
    case 'stock_defect':
      return `${who} registrou defeito em ${item} do estoque${entry.reason ? `: ${entry.reason}` : ''}`
    case 'production_stage':
      return `${who} moveu ${item} para ${entry.stage ?? ''}`.trim()
    case 'alert':
      return `${who} marcou ${item} como ${entry.alert === 'late' ? 'Atrasada' : 'Pode atrasar'}`
    default: {
      // A kind the API adds later fails the build here, not on screen.
      const unreachable: never = kind
      return unreachable
    }
  }
}

/**
 * boardOrStockMove words the moves of milestone 6 that read differently from
 * a plain "marcou … como": a stock item installed ("instalada (estoque)"), and
 * the board's moves of an in-house item (an entry with a `stage`, or a move
 * back to "Na fila"): "iniciou a produção de", "marcou … como pronto",
 * "marcou … com defeito: {nota}" and "voltou … para {etapa}". It is null for
 * any other move. A board move that goes forward between stages is the
 * `production_stage` kind, not this one.
 */
function boardOrStockMove(who: string, entry: HistoryEntry, items: Order['items']): string | null {
  if (entry.itemTo === undefined) return null
  const item = entry.itemName ?? 'um item'
  const mode = items.find((candidate) => candidate.id === entry.itemId)?.sourcingMode ?? 'to_order'
  if (mode === 'stock') return entry.itemTo === 'installed' ? `${who} marcou ${item} como instalada (estoque)` : null
  // Only the board moves with a stage, or takes a job out of production; the order screen's own moves keep the plain "marcou … como …".
  if (mode !== 'in_house' || (entry.stage === undefined && entry.itemFrom !== 'in_production')) return null
  if (entry.itemTo === 'planned') return `${who} voltou ${item} para Na fila`
  if (entry.itemTo === 'ready') return `${who} marcou ${item} como pronto`
  if (entry.itemTo !== 'in_production') return null
  if (entry.check === 'defective') return `${who} marcou ${item} com defeito${entry.reason ? `: ${entry.reason}` : ''}`
  if (entry.itemFrom === 'planned') return `${who} iniciou a produção de ${item}`
  return `${who} voltou ${item} para ${entry.stage ?? ''}`.trim()
}

function itemMove(entry: HistoryEntry, items: Order['items']): string {
  if (entry.itemTo === undefined) return ''
  const mode = items.find((item) => item.id === entry.itemId)?.sourcingMode ?? 'to_order'
  const check = entry.check === 'defective' ? ' (com defeito)' : ''
  return ` como ${itemStatusLabel(entry.itemTo, mode).toLowerCase()}${check}`
}

/** purchased are the states a bought item reaches through Compras and Receber itens. */
const purchased: readonly NonNullable<HistoryEntry['itemTo']>[] = ['sent_to_supplier', 'in_transit', 'received', 'to_buy']

/**
 * purchasingMove words a move of a bought item that purchasing made: the
 * send, the transit mark, a receipt with its check, or an undone send (a move
 * back to "A comprar" with no check). `ref` is the pedido de compra, absent
 * for an item received at the counter. It is null for any other move.
 */
function purchasingMove(who: string, entry: HistoryEntry, items: Order['items']): string | null {
  if (entry.itemTo === undefined || !purchased.includes(entry.itemTo)) return null
  if ((items.find((item) => item.id === entry.itemId)?.sourcingMode ?? 'to_order') === 'in_house') return null
  const item = entry.itemName ?? 'um item'
  const number = entry.ref === undefined ? '' : ` (${entry.ref})`
  if (entry.check === 'defective') return `${who} recebeu ${item} com defeito${entry.reason ? `: ${entry.reason}` : ''}`
  switch (entry.itemTo) {
    case 'sent_to_supplier':
      return `${who} enviou ${item} ao fornecedor${number}`
    case 'in_transit':
      return `${who} marcou ${item} como em trânsito`
    case 'received':
      return `${who} recebeu ${item}${entry.check === 'ok' ? ' (tudo certo)' : ''}`
    default:
      return `${who} desfez o envio de ${item}${number}`
  }
}
