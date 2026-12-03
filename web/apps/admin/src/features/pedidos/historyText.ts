import type { HistoryEntry, Order } from '@encomendo/api'

import { formatCivilDate, formatMoney } from '../../format'
import { paymentMethodLabel } from '../../paymentLabels'
import type { OnlinePayment } from './charges'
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
 * 3x)": the API's entry carries no flag for it, so `online` (the Cobranças'
 * attempts by payment, from the order screen) says which payments those are.
 * The milestone 10 kinds (ADR 0039) have the system's words: "Pedido sem sinal:
 * liberado pelo sistema" and "O sistema registrou a devolução de {valor}
 * (Asaas)".
 */
export function historyText(entry: HistoryEntry, items: Order['items'], online: ReadonlyMap<string, OnlinePayment> = new Map()): string {
  const who = entry.by?.name ?? 'O sistema'
  const money = entry.amount === undefined ? '' : formatMoney(entry.amount.cents, entry.amount.currency)
  const system = systemEntry(entry, money)
  if (system !== null) return system
  switch (entry.kind) {
    case 'created':
      return entry.origin === 'store' ? 'Pedido feito pela página da loja' : `${who} criou o pedido`
    case 'client_linked':
      return 'O cliente adicionou o pedido à conta dele'
    case 'client_unlinked':
      return `${who} desvinculou o pedido da conta do cliente`
    case 'client_deleted':
      return 'O cliente excluiu a conta'
    case 'status':
      return `${who} moveu para ${entry.to?.label ?? ''}`.trim()
    case 'item':
      return purchasingMove(who, entry, items) ?? boardOrStockMove(who, entry, items) ?? `${who} marcou ${entry.itemName ?? 'um item'}${itemMove(entry, items)}`
    case 'backup_supplier':
      return `${who} usou o fornecedor reserva em ${entry.itemName ?? 'um item'}`
    case 'payment':
      return `${who} registrou ${entry.paymentKind === 'deposit' ? 'o sinal' : 'o saldo'} de ${money}${paymentForm(entry, online)}`
    case 'payment_voided':
      return `${who} anulou o pagamento de ${money}${entry.reason ? `: ${entry.reason}` : ''}`
    case 'released':
      return `${who} liberou o pedido sem o sinal`
    case 'date':
      return `${who} alterou a entrega de ${entry.oldDate === undefined ? '' : formatCivilDate(entry.oldDate)} para ${entry.newDate === undefined ? '' : formatCivilDate(entry.newDate)}${entry.reason ? `. Motivo: ${entry.reason}` : ''}`
    case 'changed':
      return `${who} alterou o pedido${entry.customerApproved === true ? ' (cliente aprovou)' : ''}`
    case 'tracking_link':
      return `${who} enviou o link de acompanhamento`
    case 'cancelled':
      return `${who} cancelou${entry.reason ? `: ${entry.reason}` : ''}`
    case 'released_no_deposit':
      return 'Pedido sem sinal: liberado pelo sistema'
    case 'payment_refunded':
      return `O sistema registrou a devolução de ${money} (Asaas)`
    case 'promised_date':
      return `${who} informou o prazo do fornecedor de ${entry.itemName ?? 'um item'}: ${entry.newDate === undefined ? '' : formatCivilDate(entry.newDate)}`
    default:
      return stockOrProduction(who, entry, entry.kind)
  }
}

/**
 * systemEntry words the kinds milestone 10 added (ADR 0039). The generated
 * `HistoryKind` does not list them yet, so the kind is compared as text; an
 * entry of any other kind is null.
 */
function systemEntry(entry: HistoryEntry, money: string): string | null {
  const kind: string = entry.kind
  if (kind === 'released_no_deposit') return 'Pedido sem sinal: liberado pelo sistema'
  if (kind === 'payment_refunded') return `O sistema registrou a devolução de ${money} (Asaas)`
  return null
}

/**
 * paymentForm is " (Pix)" for a payment recorded by hand, and for one Asaas made
 * " (Pix, Asaas)" or " (Cartão de crédito, Asaas, 3x)": the number of
 * installments only when the card was in more than one.
 */
function paymentForm(entry: HistoryEntry, online: ReadonlyMap<string, OnlinePayment>): string {
  if (entry.paymentMethod === undefined) return ''
  const label = paymentMethodLabel(entry.paymentMethod)
  const attempt = entry.paymentId === undefined ? undefined : online.get(entry.paymentId)?.attempt
  if (attempt === undefined) return ` (${label})`
  const installments = attempt.method === 'card' && attempt.installments > 1 ? `, ${attempt.installments}x` : ''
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
