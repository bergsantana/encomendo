import {
  advanceOrder,
  ApiError,
  cancelOrder,
  changeDeliveryDate,
  getOrder,
  getSettings,
  type HistoryEntry,
  moveOrderItem,
  newIdempotencyKey,
  type Order,
  orderHistory,
  orderProductionJobs,
  type OrderPurchase,
  orderPurchases,
  type ProductionJobState,
  recordPayment,
  recordStockDefect,
  releaseOrder,
  sendTrackingLink,
  stopOrderMeasurement,
  type TrackingInput,
  type TrackingLink,
  unlinkOrderClient,
  useBackupSupplier,
  voidPayment,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage, issuesByField } from '../../errorMessage'
import { formatCivilDate, formatMoney } from '../../format'
import type { PaymentKind, PaymentMethod } from '../../paymentLabels'
import { type Handover, type ItemCheck, type ItemStatus, defectNoteMessage, itemStatusLabel, stockDefectReserved, stockDefectToBuy } from './labels'
import { openWhatsapp } from '../../openLink'
import { onlinePaymentOnly } from '../../paymentProblems'
import { trackingField } from '../../trackingForm'

const conflictMessage = 'Outra pessoa alterou este pedido. Recarregue para ver a versão atual.'
/** movedByPurchasingMessage is the refusal of a manual move of a bought item (`item_moved_by_purchasing`, ADR 0031). */
const movedByPurchasingMessage = 'Este item é movido por Compras. Use Compras ou Receber itens.'
/** movedByProductionMessage is the refusal of a manual move of an in-house item the board moves (`item_moved_by_production`, ADR 0032). */
const movedByProductionMessage = 'Este item é movido pela Produção. Use o quadro de Produção.'
/** notLinkedMessage is the refusal of "Desvincular" on an order no client account holds any more (`not_linked`; docs/product/design-document.md, Changes to Pedidos). */
const notLinkedMessage = 'Este pedido não está mais na conta de um cliente. Recarregue para ver a situação atual.'
/** notReservedMessage is the refusal of "Registrar defeito" on an item that is no longer reserved from stock; not in the design document. */
const notReservedMessage = 'Este item não está mais reservado do estoque. Recarregue para ver a situação atual.'
const historySize = 50

/** PaymentInput is what "Registrar pagamento" sends, with the amount already in cents. */
export interface PaymentInput {
  kind: PaymentKind
  amountCents: number
  method: PaymentMethod
}

/**
 * useOrderStore backs the order screen: one order with its history and
 * every action on it (move an item, advance, record or void a payment,
 * release, change the date, send the tracking link, cancel). Every write
 * sends the `version` read, and the answer replaces the order, so the screen
 * always shows what the API says; nothing is worked out here. The wa.me
 * links are the API's and are only opened. The bought items also read what
 * purchasing knows of them (`purchases`, by item): their pedido de compra,
 * the supplier's promised date and the chat link. A payment keeps its
 * `Idempotency-Key` across retries until its input changes or it succeeds.
 */
export const useOrderStore = defineStore('order', () => {
  const order = shallowRef<Order | null>(null)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  /** timeZone is the store's, for the dates of instants such as "Criado em"; undefined until read. */
  const timeZone = ref<string | undefined>(undefined)
  const busy = ref(false)
  /** notice is what the last action did, such as "Pedido cancelado." */
  const notice = ref<string | null>(null)
  /**
   * whatsappUrl is the wa.me link the last action's answer carried. The
   * action opens it at once, but a browser may refuse that once the click's
   * user activation is gone (iOS Safari), so the screen also shows it as
   * "Abrir o WhatsApp" until the next action.
   */
  const whatsappUrl = ref<string | null>(null)
  /** unlinkedUrl is the wa.me link that sends the client the order's new tracking link, after "Desvincular"; shown as "Enviar pelo WhatsApp" until the next action. */
  const unlinkedUrl = ref<string | null>(null)
  /** error is the refusal of an action done from the page; `dialogError` is that of an action done in a dialog. */
  const error = ref<string | null>(null)
  const dialogError = ref<string | null>(null)
  /** guardMessage is why "Mover para …" was refused, under the buttons. */
  const guardMessage = ref<string | null>(null)
  const conflict = ref(false)
  /** shipmentErrors are the API's messages for the carrier and code typed with "Marcar como entregue", by field (`carrier`, `carrierName`, `code`). */
  const shipmentErrors = ref<Record<string, string>>({})

  /** purchases is what purchasing knows of the bought items, by order item; items made in house have none. */
  const purchases = shallowRef<Readonly<Record<string, OrderPurchase>>>({})

  /** production says whether the store uses Produção própria; only then the order reads the board's jobs. */
  const production = ref(false)
  /** jobs are the production jobs of the in-house items, by order item: their stage and responsável. */
  const jobs = shallowRef<Readonly<Record<string, ProductionJobState>>>({})

  const history = shallowRef<HistoryEntry[]>([])
  const historyCursor = ref<string | undefined>(undefined)
  const historyLoading = ref(false)
  const historyError = ref<string | null>(null)

  let paymentKey: string | null = null
  let paymentBody = ''
  let historyRead = 0
  let openRead = 0

  function currentOrder(): Order {
    if (order.value === null) throw new Error('no order is open')
    return order.value
  }

  // ---- Reading ----

  async function readHistory(cursor: string | undefined): Promise<void> {
    const current = order.value
    if (current === null) return
    const read = ++historyRead
    historyLoading.value = true
    historyError.value = null
    try {
      const page = await orderHistory(api, current.id, { cursor, limit: historySize })
      if (read !== historyRead) return
      history.value = cursor === undefined ? page.items : [...history.value, ...page.items]
      historyCursor.value = page.nextCursor
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (read === historyRead) historyError.value = errorMessage(failure)
    } finally {
      if (read === historyRead) historyLoading.value = false
    }
  }

  /** readPurchases reads the bought items' purchasing details. Without them the screen simply shows less, so a failed read says nothing. */
  async function readPurchases(orderId: string): Promise<void> {
    try {
      const answer = await orderPurchases(api, orderId)
      if (order.value?.id === orderId) purchases.value = Object.fromEntries(answer.items.map((purchase) => [purchase.orderItemId, purchase]))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** readJobs reads the stage and the responsável of the in-house items. Like the purchases, a failed read only shows less. */
  async function readJobs(orderId: string): Promise<void> {
    if (!production.value) return
    try {
      const answer = await orderProductionJobs(api, orderId)
      if (order.value?.id === orderId) jobs.value = Object.fromEntries(answer.jobs.map((job) => [job.orderItemId, job]))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  function reset(): void {
    order.value = null
    purchases.value = {}
    jobs.value = {}
    production.value = false
    loadError.value = null
    notice.value = null
    whatsappUrl.value = null
    unlinkedUrl.value = null
    error.value = null
    dialogError.value = null
    guardMessage.value = null
    conflict.value = false
    shipmentErrors.value = {}
    history.value = []
    historyCursor.value = undefined
    historyError.value = null
    paymentKey = null
    paymentBody = ''
    historyRead += 1
    openRead += 1
  }

  /** open reads the order, the store's time zone and the history. */
  async function open(orderId: string): Promise<void> {
    reset()
    const mine = openRead
    loading.value = true
    try {
      const [read, settings] = await Promise.all([getOrder(api, orderId), getSettings(api).catch(() => null)])
      // Another order was opened meanwhile: its answer is the one to show.
      if (mine !== openRead) return
      order.value = read
      timeZone.value = settings?.timeZone
      production.value = settings?.productionEnabled === true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure, { not_found: 'Pedido não encontrado.' })
      return
    } finally {
      loading.value = false
    }
    await Promise.all([readHistory(undefined), readPurchases(orderId), readJobs(orderId)])
  }

  /** reload reads the open order again ("Recarregar"), dropping every message. */
  async function reload(): Promise<void> {
    const current = order.value
    if (current !== null) await open(current.id)
  }

  /** loadMoreHistory appends the next page of the history. */
  async function loadMoreHistory(): Promise<void> {
    if (historyCursor.value !== undefined) await readHistory(historyCursor.value)
  }

  // ---- Writing ----

  /**
   * act runs a write and, on success, takes the order it answered. A refusal
   * becomes the message above the page, or in the dialog when `inDialog`;
   * `own` is the screen's wording for the codes it expects. It resolves
   * whether the write worked.
   */
  async function act<T>(
    write: () => Promise<T>,
    take: (answer: T) => Order,
    options: { inDialog?: boolean; own?: Partial<Record<string, string>>; stale?: readonly string[] } = {},
  ): Promise<boolean> {
    busy.value = true
    error.value = null
    whatsappUrl.value = null
    unlinkedUrl.value = null
    dialogError.value = null
    guardMessage.value = null
    conflict.value = false
    try {
      const answer = await write()
      order.value = take(answer)
      void readHistory(undefined)
      void readPurchases(order.value.id)
      void readJobs(order.value.id)
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      conflict.value = failure.code === 'version_conflict' || (options.stale?.includes(failure.code) ?? false)
      const message = errorMessage(failure, { version_conflict: conflictMessage, ...options.own })
      // A conflict is shown on the page with "Recarregar", even from a dialog: every retry would send the same stale version.
      if (options.inDialog === true && !conflict.value) dialogError.value = message
      else error.value = message
      return false
    } finally {
      busy.value = false
    }
  }

  /** guardText is why the move was refused, in the design document's words. */
  function guardText(guard: string | undefined, current: Order): string | null {
    if (guard === 'deposit_unpaid') return 'O sinal ainda não foi pago. Registre o sinal ou libere o pedido sem ele.'
    if (guard === 'items_not_ready') return 'Nem todos os itens chegaram e foram conferidos.'
    if (guard === 'balance_unpaid') return `Falta receber o saldo de ${formatMoney(current.balanceDue.cents, current.balanceDue.currency)}.`
    // ADR 0041: Enviado needs a tracking code; Entregue needs the tracking to say delivered.
    if (guard === 'tracking_code_missing') return 'Informe o código de rastreio ou compre a etiqueta antes.'
    if (guard === 'not_delivered') return 'O rastreio ainda não confirmou a entrega.'
    return null
  }

  /** shippedLabel is the word of the status the refused move aimed at, which is the order's own shipped status. */
  function shippedLabel(current: Order, to: string): string {
    return current.workflow.statuses.find((candidate) => candidate.key === to)?.label ?? 'este status'
  }

  /**
   * advance moves the order to a status of its workflow. A guard that does
   * not hold shows its own message under the buttons; the handover status
   * also sends how the order was handed over and, for a delivery, the
   * optional carrier and code of "Marcar como entregue" (ADR 0038), whose
   * refusal by field is kept in `shipmentErrors` for the dialog.
   */
  async function advance(to: string, handover?: Handover, shipment?: TrackingInput): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const status = current.moves.find((move) => move.key === to)
    busy.value = true
    error.value = null
    whatsappUrl.value = null
    dialogError.value = null
    guardMessage.value = null
    conflict.value = false
    shipmentErrors.value = {}
    try {
      order.value = await advanceOrder(api, current.id, {
        to,
        version: current.version,
        ...(handover === undefined ? {} : { handover }),
        ...(shipment === undefined ? {} : { shipment }),
      })
      void readHistory(undefined)
      if (shipment !== undefined) notice.value = 'Pedido entregue.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      conflict.value = failure.code === 'version_conflict'
      shipmentErrors.value = Object.fromEntries(Object.entries(issuesByField(failure)).filter(([field]) => field.startsWith('shipment.')).map(([field, message]) => [trackingField(field), message]))
      if (failure.code === 'guard_failed') guardMessage.value = guardText(failure.guard, current) ?? errorMessage(failure)
      else if (failure.code === 'invalid_transition') guardMessage.value = `Este pedido não pode ir para ${status?.label ?? 'este status'}.`
      else if (failure.code === 'shipped_not_applicable') guardMessage.value = `Só pedidos com frete por transportadora passam por ${shippedLabel(current, to)}.`
      else if (Object.keys(shipmentErrors.value).length > 0) error.value = 'Confira os campos destacados.'
      else error.value = errorMessage(failure, { version_conflict: conflictMessage })
      return false
    } finally {
      busy.value = false
    }
  }

  /**
   * adopt takes an order another call answered (a typed code makes the order
   * move on) as the open one, and reads the history again.
   */
  function adopt(next: Order): void {
    order.value = next
    void readHistory(undefined)
  }

  /**
   * moveItem moves one item along its lifecycle. A defective item goes back,
   * and the screen says where: "{item} voltou para A comprar."
   */
  async function moveItem(itemId: string, to: ItemStatus, check?: ItemCheck): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const moved = await act(
      () => moveOrderItem(api, current.id, itemId, { to, version: current.version, ...(check === undefined ? {} : { check }) }),
      (answer) => answer,
      { own: { item_moved_by_purchasing: movedByPurchasingMessage, item_moved_by_production: movedByProductionMessage } },
    )
    if (!moved || check !== 'defective') return moved
    const back = order.value?.items.find((item) => item.id === itemId)
    if (back !== undefined) notice.value = `${back.name} voltou para ${itemStatusLabel(back.status, back.sourcingMode)}.`
    return moved
  }

  /**
   * recordDefect is "Com defeito" on an item reserved from stock (owner and
   * admin): one unit leaves the stock with the note. The answer says whether
   * another unit was reserved or the item went to Compras as "Sem estoque", and
   * the notice says which.
   */
  async function recordDefect(itemId: string, note: string): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const done = await act(() => recordStockDefect(api, current.id, itemId, { note, version: current.version }), (answer) => answer, {
      inDialog: true,
      own: { invalid_item_move: notReservedMessage, invalid: defectNoteMessage(current.items.find((candidate) => candidate.id === itemId)?.name ?? 'o item') },
      // The item is no longer where the screen says: the same way out as a stale version, "Recarregar".
      stale: ['invalid_item_move'],
    })
    if (!done) return false
    const item = order.value?.items.find((candidate) => candidate.id === itemId)
    if (item !== undefined) notice.value = item.stockState === 'reserved' ? stockDefectReserved(item.name) : stockDefectToBuy(item.name)
    return true
  }

  /** switchSupplier moves a bought item to its backup supplier ("Usar o fornecedor reserva"). */
  async function switchSupplier(itemId: string): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const switched = await act(
      () => useBackupSupplier(api, current.id, itemId, { version: current.version }),
      (answer) => answer,
      { own: { no_backup_supplier: 'Este item não tem fornecedor reserva ou já foi comprado.' } },
    )
    const item = order.value?.items.find((candidate) => candidate.id === itemId)
    if (switched && item?.supplier !== undefined) notice.value = `${item.name} agora vem de ${item.supplier.name}. Previsto: ${formatCivilDate(item.expectedDate)}.`
    return switched
  }

  /**
   * pay records a payment. The key of the user action is made when the input
   * is new and kept while it stays the same, so a retry after a lost answer
   * never records it twice.
   */
  async function pay(input: PaymentInput): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const body = { ...input, version: current.version }
    const text = JSON.stringify(body)
    if (paymentKey === null || text !== paymentBody) {
      paymentKey = newIdempotencyKey()
      paymentBody = text
    }
    const key = paymentKey
    const paid = await act(
      () => recordPayment(api, current.id, body, key),
      (answer) => answer,
      {
        inDialog: true,
        own: {
          payment_exceeds_due: `O valor passa do que falta pagar (${formatMoney(current.balanceDue.cents, current.balanceDue.currency)}).`,
          invalid: 'Informe um valor maior que zero.',
          idempotency_key_reused: 'Esta chave já foi usada em outro pedido.',
          online_payment_only: onlinePaymentOnly,
        },
      },
    )
    if (paid) {
      paymentKey = null
      notice.value = 'Pagamento registrado.'
    }
    return paid
  }

  /** voidPayment voids a wrong payment with its reason (owner). */
  async function annul(paymentId: string, reason: string): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const done = await act(() => voidPayment(api, current.id, paymentId, { reason, version: current.version }), (answer) => answer, {
      inDialog: true,
      own: { invalid: 'Informe o motivo.' },
    })
    if (done) notice.value = 'Pagamento anulado.'
    return done
  }

  /** release lets the order go ahead without the deposit (owner). */
  async function release(): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const done = await act(() => releaseOrder(api, current.id, { version: current.version }), (answer) => answer, { inDialog: true })
    if (done) notice.value = 'Pedido liberado.'
    return done
  }

  /** changeDate moves the promised date and opens the wa.me link that tells the client. */
  async function changeDate(date: string, reason: string): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const text = reason.trim()
    const done = await act(
      () => changeDeliveryDate(api, current.id, { date, version: current.version, ...(text === '' ? {} : { reason: text }) }),
      (answer) => {
        openWhatsapp(answer.whatsappUrl)
        whatsappUrl.value = answer.whatsappUrl
        return answer.order
      },
      { inDialog: true, own: { invalid: 'Escolha uma data a partir de hoje.' } },
    )
    if (done) notice.value = 'Data alterada. Envie a mensagem para avisar o cliente.'
    return done
  }

  /** refreshOrder reads the open order again without clearing the screen's messages; a failed read leaves the order as it was. */
  async function refreshOrder(orderId: string): Promise<void> {
    try {
      const read = await getOrder(api, orderId)
      if (order.value?.id === orderId) order.value = read
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /**
   * announceLink opens WhatsApp with a new tracking link the API made (for the
   * order's link or for a Cobrança's, which rotate the same token) and shows
   * "Link de acompanhamento criado.". Making the link rotates the order's
   * token, a write that moves its version on, and the answer does not carry
   * the order: read it again, or the next write would send the old version
   * and be refused as a conflict.
   */
  async function announceLink(orderId: string, link: TrackingLink): Promise<void> {
    openWhatsapp(link.whatsappUrl)
    whatsappUrl.value = link.whatsappUrl
    notice.value = 'Link de acompanhamento criado.'
    await refreshOrder(orderId)
    void readHistory(undefined)
  }

  /** sendTracking issues a new tracking link and opens WhatsApp with it; the previous link stops working. */
  async function sendTracking(): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    busy.value = true
    error.value = null
    whatsappUrl.value = null
    try {
      await announceLink(current.id, await sendTrackingLink(api, current.id))
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure)
      return false
    } finally {
      busy.value = false
    }
  }

  /** cancel cancels the order with its reason; the payments stay as recorded. */
  async function cancel(reason: string): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const done = await act(() => cancelOrder(api, current.id, { reason: reason.trim(), version: current.version }), (answer) => answer, {
      inDialog: true,
      own: { invalid: 'Informe o motivo.' },
    })
    if (done) notice.value = 'Pedido cancelado.'
    return done
  }

  /**
   * unlink takes the order out of its client's account ("Desvincular da conta
   * do cliente"; owner and admin). The old tracking link stops working, and
   * the answer carries the new one as a wa.me message the team sends.
   */
  async function unlink(): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    let link: string | null = null
    const done = await act(
      () => unlinkOrderClient(api, current.id, { version: current.version }),
      (answer) => {
        link = answer.whatsappUrl
        return answer.order
      },
      { inDialog: true, own: { not_linked: notLinkedMessage }, stale: ['not_linked'] },
    )
    if (done) {
      notice.value = 'Pedido desvinculado. Envie o link novo ao cliente.'
      unlinkedUrl.value = link
    }
    return done
  }

  /**
   * stopMeasurement is "Parar a medição" (`order:write`, ADR 0043, phase 4): at the client's request, nothing more of the order
   * goes to Meta and it leaves the ad's results. What Meta already received stays with it. The API answers the order as it is
   * now, with `measurement.stoppedAt` and no `fromAd`.
   */
  async function stopMeasurement(): Promise<boolean> {
    const current = currentOrder()
    notice.value = null
    const done = await act(() => stopOrderMeasurement(api, current.id), (answer) => answer, { inDialog: true })
    if (done) notice.value = 'Medição parada.'
    return done
  }

  /** openUnlinkedLink opens the wa.me message with the new tracking link, for "Enviar pelo WhatsApp"; it goes through `openWhatsapp`, as every wa.me link does, so the Android shell opens it outside. */
  function openUnlinkedLink(): void {
    if (unlinkedUrl.value !== null) openWhatsapp(unlinkedUrl.value)
  }

  /** openWhatsappLink opens the wa.me link of the last action again, for the "Abrir o WhatsApp" button. */
  function openWhatsappLink(): void {
    if (whatsappUrl.value !== null) openWhatsapp(whatsappUrl.value)
  }

  /** openChat opens the customer's chat with the link the API sent on the order. */
  function openChat(): void {
    if (order.value !== null) openWhatsapp(order.value.customer.whatsappUrl)
  }

  /** openSupplierChat opens the supplier's chat of a delayed item, with the link the API sent for it (only to the roles that buy). */
  function openSupplierChat(itemId: string): void {
    const url = purchases.value[itemId]?.supplierChatUrl
    if (url !== undefined) openWhatsapp(url)
  }

  /** clearDialogError forgets the refusal shown in a dialog, when it is opened or closed. */
  function clearDialogError(): void {
    dialogError.value = null
  }

  return {
    order,
    loading,
    loadError,
    timeZone,
    busy,
    notice,
    whatsappUrl,
    unlinkedUrl,
    error,
    dialogError,
    guardMessage,
    conflict,
    shipmentErrors,
    history,
    hasMoreHistory: computed(() => historyCursor.value !== undefined),
    historyLoading,
    historyError,
    purchases,
    production,
    jobs,
    open,
    reload,
    loadMoreHistory,
    advance,
    adopt,
    moveItem,
    recordDefect,
    switchSupplier,
    pay,
    annul,
    release,
    changeDate,
    sendTracking,
    announceLink,
    unlink,
    stopMeasurement,
    cancel,
    openWhatsappLink,
    openUnlinkedLink,
    openChat,
    openSupplierChat,
    clearDialogError,
  }
})
