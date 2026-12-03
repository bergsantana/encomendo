import {
  ApiError,
  cancelOrderCharge,
  type CreateChargeRequest,
  createOrderCharge,
  listOrderCharges,
  newIdempotencyKey,
  type OrderCharge,
  refundOrderCharge,
  sendChargeLink,
  type TrackingLink,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { formatMoney } from '../../format'
import { paymentProblems } from '../../paymentProblems'
import { onlinePayments } from './charges'

/** Money is an amount as the API sends it: integer cents and a currency. */
interface Money {
  cents: number
  currency: string
}

/** chargeNotOpen is the refusal of cancelling a Cobrança that is no longer open (`charge_not_open`); not in the design document. */
const chargeNotOpen = 'Esta cobrança já não está aberta. Recarregue para ver a situação.'
/** chargeAlreadyPaid is the refusal of cancelling a Cobrança Asaas says was paid meanwhile (`charge_already_paid`); not in the design document. */
const chargeAlreadyPaid = 'Esta cobrança acabou de ser paga. O pagamento é registrado no pedido.'
/** nothingToCharge is the refusal of a Cobrança for an amount the order no longer owes (`nothing_to_charge`); not in the design document. */
const nothingToCharge = 'O pedido não tem mais nada a cobrar disso. Recarregue para ver a situação.'
/** noHoldMoney is the refusal of giving back a payment that holds no money (`charge_state`); not in the design document. */
const holdsNoMoney = 'Este pagamento não tem valor a devolver. Recarregue para ver a situação.'

/**
 * useChargeStore backs "Cobranças" of the order screen: the order's online
 * Cobranças as the API lists them (never worked out here), "Cobrar pelo
 * Asaas", "Cancelar cobrança", "Enviar pelo WhatsApp" and "Devolver pelo
 * Asaas". While the server's Asaas switch is off the list answers 404, which
 * reads as "no online payment here": `available` is false and the screen
 * shows nothing of it. The list itself says whether the account is approved
 * and the online minimum, for every role that reads orders. A create and a
 * refund keep their `Idempotency-Key` across retries until the input changes
 * or they succeed.
 */
export const useChargeStore = defineStore('charges', () => {
  /** available is false when the API answered 404 (Asaas off on this server), and null before the first read. */
  const available = ref<boolean | null>(null)
  const charges = shallowRef<OrderCharge[]>([])
  /** minimum is the least an online payment may be, as the Cobranças list sent it. */
  const minimum = shallowRef<Money | null>(null)
  /** approved is whether the Asaas account is approved, as the Cobranças list sent it; null before the first read. */
  const approved = ref<boolean | null>(null)
  const busy = ref(false)
  /** error is a refusal of an action done from the page; `dialogError` is that of one done in a dialog. */
  const error = ref<string | null>(null)
  const dialogError = ref<string | null>(null)
  const notice = ref<string | null>(null)
  /** created is the Cobrança just made, for "Cobrança criada." and "Enviar pelo WhatsApp". */
  const created = shallowRef<OrderCharge | null>(null)
  let createKey: string | null = null
  let createBody = ''
  let refundKey: string | null = null
  let refundBody = ''
  let read = 0

  /** online indexes the attempts that became an order payment, by the payment. */
  const online = computed(() => onlinePayments(charges.value))

  function reset(): void {
    read += 1
    available.value = null
    charges.value = []
    minimum.value = null
    approved.value = null
    error.value = null
    dialogError.value = null
    notice.value = null
    created.value = null
    createKey = null
    createBody = ''
    refundKey = null
    refundBody = ''
  }

  /** refresh reads the Cobranças again without clearing the messages; a 404 means the feature is off here. */
  async function refresh(orderId: string): Promise<void> {
    const mine = read
    try {
      const list = await listOrderCharges(api, orderId)
      if (mine !== read) return
      charges.value = list.items
      approved.value = list.approved
      minimum.value = list.minimum
      available.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return
      if (failure.status === 404) available.value = false
      else error.value = errorMessage(failure, paymentProblems)
    }
  }

  /** open forgets the previous order's Cobranças and reads this one's. */
  async function open(orderId: string): Promise<void> {
    reset()
    await refresh(orderId)
  }

  /**
   * act runs a write on a Cobrança. A refusal becomes the message above the
   * list, or in the dialog when `inDialog`; `own` is the wording for the codes
   * it expects. On success the list is read again. It resolves whether the
   * write worked.
   */
  async function act(orderId: string, write: () => Promise<OrderCharge>, options: { inDialog?: boolean; own?: Partial<Record<string, string>> }): Promise<OrderCharge | null> {
    busy.value = true
    error.value = null
    dialogError.value = null
    notice.value = null
    try {
      const answer = await write()
      await refresh(orderId)
      return answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // A refused field says what to fix in its own words, such as "O valor passa do que pode ser devolvido (R$ 100,00)."
      const issue = failure.code === 'invalid' ? failure.fieldIssues[0]?.message : undefined
      const message = issue ?? errorMessage(failure, { ...paymentProblems, ...options.own })
      if (options.inDialog === true) dialogError.value = message
      else error.value = message
      return null
    } finally {
      busy.value = false
    }
  }

  /** create is "Criar cobrança": a Cobrança for what the order still owes of `kind`. */
  async function create(orderId: string, kind: CreateChargeRequest['kind']): Promise<boolean> {
    created.value = null
    const body = { kind }
    const text = JSON.stringify(body)
    if (createKey === null || text !== createBody) {
      createKey = newIdempotencyKey()
      createBody = text
    }
    const key = createKey
    const made = await act(orderId, () => createOrderCharge(api, orderId, body, key), {
      inDialog: true,
      own: { nothing_to_charge: nothingToCharge, invalid: 'Escolha o que cobrar.' },
    })
    if (made === null) return false
    createKey = null
    created.value = made
    return true
  }

  /** cancel is "Cancelar cobrança": the link stops working. */
  async function cancel(orderId: string, chargeId: string, amount: Money): Promise<boolean> {
    const done = await act(orderId, () => cancelOrderCharge(api, orderId, chargeId), {
      inDialog: true,
      own: { charge_not_open: chargeNotOpen, charge_already_paid: chargeAlreadyPaid },
    })
    if (done !== null) notice.value = `Cobrança de ${formatMoney(amount.cents, amount.currency)} cancelada.`
    return done !== null
  }

  /**
   * sendLink is "Enviar pelo WhatsApp" of a Cobrança: the API rotates the
   * order's tracking link and builds the message from the Cobrança's own kind
   * and amount. It resolves the link to open, or null after a refusal, shown
   * in the open dialog.
   */
  async function sendLink(orderId: string, chargeId: string): Promise<TrackingLink | null> {
    busy.value = true
    dialogError.value = null
    try {
      return await sendChargeLink(api, orderId, chargeId)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      dialogError.value = errorMessage(failure, { ...paymentProblems, charge_not_open: chargeNotOpen })
      return null
    } finally {
      busy.value = false
    }
  }

  /** refund is "Devolver pelo Asaas" (owner): all of the attempt when `amountCents` is left out, or that part of it. */
  async function refund(orderId: string, chargeId: string, attemptId: string, amountCents?: number): Promise<boolean> {
    const body = { attemptId, ...(amountCents === undefined ? {} : { amountCents }) }
    const text = JSON.stringify([chargeId, body])
    if (refundKey === null || text !== refundBody) {
      refundKey = newIdempotencyKey()
      refundBody = text
    }
    const key = refundKey
    const done = await act(orderId, () => refundOrderCharge(api, orderId, chargeId, body, key), {
      inDialog: true,
      own: { charge_state: holdsNoMoney, invalid: 'Informe um valor maior que zero.' },
    })
    if (done === null) return false
    refundKey = null
    notice.value = 'Devolução pedida ao Asaas.'
    return true
  }

  /** clearDialog forgets the refusal and the result of the last dialog, when one is opened or closed. */
  function clearDialog(): void {
    dialogError.value = null
    created.value = null
  }

  return { available, charges, online, minimum, approved, busy, error, dialogError, notice, created, open, refresh, create, cancel, sendLink, refund, clearDialog }
})
