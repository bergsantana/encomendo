import {
  addOrderTrackingCode,
  ApiError,
  buyShippingLabel,
  cancelShippingLabel,
  type LabelPurchase,
  listOrderShipments,
  newIdempotencyKey,
  type Order,
  type OrderShipments,
  printShippingLabel,
  removeOrderTrackingCode,
  sendShipmentMessage,
  type TrackingInput,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage, issuesByField } from '../../errorMessage'
import { isWhatsappUrl, openWhatsapp } from '../../openLink'
import { shippingProblems } from '../../shippingLabels'
import { trackingField } from '../../trackingForm'
import { useOrderStore } from './orderStore'

const conflictMessage = 'Outra pessoa alterou este pedido. Recarregue para ver a versão atual.'
const printFailed = 'Não foi possível abrir a etiqueta agora. Tente de novo em instantes.'
const notDelivery = 'O código de rastreio é só para pedidos com entrega.'
const labelNotPossible = 'Este pedido não pode ter etiqueta agora.'
const postedMessage = 'A etiqueta já foi postada e não pode ser cancelada.'
const fixTheFields = 'Confira os campos destacados.'

/** LabelInput is what "Comprar etiqueta" sends: the recipient's CPF (when the carrier asks) and the optional "Chave da nota fiscal", as digits. */
export interface LabelInput {
  recipientDocument?: string
  invoiceKey?: string
}

/**
 * useShipmentStore backs "Envio" on the order screen (ADR 0038): the order's
 * packages with their codes and events, and every action on them: typing a
 * code, removing it, "Comprar etiqueta", "Imprimir etiqueta", "Cancelar
 * etiqueta" and "Enviar código pelo WhatsApp". The state of each package, the
 * events and the label's cost (the Dono's only) are the API's. A typed code
 * moves the order's version on, so its answer is handed to the order store.
 * A purchase keeps its `Idempotency-Key` across retries until its input
 * changes or it succeeds, so a retry never buys a label twice; a purchase that
 * stopped for balance is resumed by the same call.
 */
export const useShipmentStore = defineStore('shipments', () => {
  const orders = useOrderStore()
  const shipments = shallowRef<OrderShipments | null>(null)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const busy = ref(false)
  /** notice is what the last action did, such as "Etiqueta cancelada."; `error` is a refusal shown on the page. */
  const notice = ref<string | null>(null)
  const error = ref<string | null>(null)
  /** dialogError and fieldErrors are the refusal shown in the dialog that made the call; the fields are keyed `carrier`, `carrierName`, `code`, `recipientDocument` and `invoiceKey`. */
  const dialogError = ref<string | null>(null)
  const fieldErrors = ref<Record<string, string>>({})
  /** needsDocument turns on "CPF de quem recebe": the API said the carrier needs it. */
  const needsDocument = ref(false)
  /** balanceShort is true when the purchase stopped for lack of balance at Melhor Envio: the dialog offers "Abrir o Melhor Envio". */
  const balanceShort = ref(false)
  /** purchased is the answer of the last "Comprar etiqueta", for the dialog's "Etiqueta comprada." */
  const purchased = shallowRef<LabelPurchase | null>(null)
  /** printUrl is the label page the last "Imprimir etiqueta" got, kept as a link in case the browser refused to open it. */
  const printUrl = ref<string | null>(null)

  let buyKey: string | null = null
  let buyBody = ''
  let read = 0

  function clearMessages(): void {
    notice.value = null
    error.value = null
    dialogError.value = null
    fieldErrors.value = {}
    printUrl.value = null
  }

  /** open reads the order's shipments. A failed read says why and leaves the block with nothing to show. */
  async function open(orderId: string): Promise<void> {
    const mine = ++read
    shipments.value = null
    loadError.value = null
    clearMessages()
    purchased.value = null
    needsDocument.value = false
    balanceShort.value = false
    buyKey = null
    buyBody = ''
    loading.value = true
    try {
      const answer = await listOrderShipments(api, orderId)
      if (mine === read) shipments.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === read) loadError.value = errorMessage(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** refresh reads the shipments again after an action, keeping the messages; a failed read leaves them as they were. */
  async function refresh(orderId: string): Promise<void> {
    try {
      const answer = await listOrderShipments(api, orderId)
      shipments.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** report turns a refusal into the message of the page, or of the dialog that asked, with the field issues of a 400. */
  function report(failure: ApiError, inDialog: boolean, own: Partial<Record<string, string>> = {}): void {
    const issues = Object.fromEntries(Object.entries(issuesByField(failure)).map(([field, message]) => [trackingField(field), message]))
    const message = Object.keys(issues).length > 0 ? fixTheFields : errorMessage(failure, { ...shippingProblems, version_conflict: conflictMessage, ...own })
    if (inDialog) {
      fieldErrors.value = issues
      dialogError.value = message
    } else error.value = message
  }

  /**
   * addCode is "Informar código de rastreio": it types a carrier and code on
   * the order. The answer carries the order, which moved on, so it replaces the
   * open one. It resolves whether it worked; a refusal stays in the dialog.
   */
  async function addCode(order: Order, tracking: TrackingInput): Promise<boolean> {
    clearMessages()
    busy.value = true
    try {
      const answer = await addOrderTrackingCode(api, order.id, { tracking, version: order.version })
      orders.adopt(answer.order)
      await refresh(order.id)
      notice.value = 'Código de rastreio salvo.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      report(failure, true, { invalid: fixTheFields, order_not_editable: notDelivery })
      return false
    } finally {
      busy.value = false
    }
  }

  /** removeCode is "Remover código": a typed code goes (a label is cancelled instead). */
  async function removeCode(orderId: string, shipmentId: string): Promise<boolean> {
    clearMessages()
    busy.value = true
    try {
      await removeOrderTrackingCode(api, orderId, shipmentId)
      await refresh(orderId)
      notice.value = 'Código removido.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      report(failure, true, { shipment_state: 'Só um código digitado pode ser removido. Cancele a etiqueta.' })
      return false
    } finally {
      busy.value = false
    }
  }

  /**
   * buyLabel is "Comprar etiqueta" (the Dono and the Admin). A refusal about
   * the recipient's CPF turns the CPF field on; a balance that is too low is
   * kept apart so the dialog can offer "Abrir o Melhor Envio". It resolves
   * whether the labels were bought.
   */
  async function buyLabel(orderId: string, input: LabelInput): Promise<boolean> {
    clearMessages()
    balanceShort.value = false
    busy.value = true
    const text = JSON.stringify(input)
    if (buyKey === null || text !== buyBody) {
      buyKey = newIdempotencyKey()
      buyBody = text
    }
    const key = buyKey
    try {
      purchased.value = await buyShippingLabel(api, orderId, input, key)
      buyKey = null
      await refresh(orderId)
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (issuesByField(failure).recipientDocument !== undefined) needsDocument.value = true
      balanceShort.value = failure.code === 'shipping_balance'
      report(failure, true, { label_state: labelNotPossible, invalid: fixTheFields })
      return false
    } finally {
      busy.value = false
    }
  }

  /** forgetPurchase drops the last purchase's answer when its dialog closes, so the next one starts clean. */
  function forgetPurchase(): void {
    purchased.value = null
    needsDocument.value = false
    balanceShort.value = false
    dialogError.value = null
    fieldErrors.value = {}
    buyKey = null
    buyBody = ''
  }

  /** print is "Imprimir etiqueta": it opens Melhor Envio's page in a new tab and keeps the address as a link, because a browser may refuse a tab opened after a call. */
  async function print(orderId: string, shipmentId: string): Promise<void> {
    clearMessages()
    busy.value = true
    try {
      const { url } = await printShippingLabel(api, orderId, shipmentId)
      if (!isWebAddress(url)) {
        error.value = printFailed
        return
      }
      printUrl.value = url
      window.open(url, '_blank', 'noopener')
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure, { ...shippingProblems, shipment_state: printFailed })
    } finally {
      busy.value = false
    }
  }

  /** cancel is "Cancelar etiqueta": the money goes back to the store's balance at Melhor Envio. Once posted the API refuses. */
  async function cancel(orderId: string, shipmentId: string): Promise<boolean> {
    clearMessages()
    busy.value = true
    try {
      await cancelShippingLabel(api, orderId, shipmentId)
      await refresh(orderId)
      notice.value = 'Etiqueta cancelada.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      report(failure, true, { shipment_state: postedMessage })
      return false
    } finally {
      busy.value = false
    }
  }

  /** sendCode is "Enviar código pelo WhatsApp": the API makes the wa.me message and it is only opened. */
  async function sendCode(orderId: string, shipmentId: string): Promise<void> {
    clearMessages()
    busy.value = true
    try {
      const { whatsappUrl } = await sendShipmentMessage(api, orderId, shipmentId)
      if (isWhatsappUrl(whatsappUrl)) openWhatsapp(whatsappUrl)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure, { shipment_state: 'Este envio ainda não tem código de rastreio.' })
    } finally {
      busy.value = false
    }
  }

  /** clearDialog forgets the refusal shown in a dialog, when it opens or closes. */
  function clearDialog(): void {
    dialogError.value = null
    fieldErrors.value = {}
  }

  return {
    shipments,
    loading,
    loadError,
    busy,
    notice,
    error,
    dialogError,
    fieldErrors,
    needsDocument,
    balanceShort,
    purchased,
    printUrl,
    open,
    refresh,
    addCode,
    removeCode,
    buyLabel,
    forgetPurchase,
    print,
    cancel,
    sendCode,
    clearDialog,
  }
})

/** isWebAddress says whether the API gave an http(s) address, the only kind a printed label may open. */
function isWebAddress(text: string): boolean {
  try {
    const url = new URL(text)
    return url.protocol === 'https:' || url.protocol === 'http:'
  } catch {
    return false
  }
}
