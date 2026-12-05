import {
  ApiError,
  checkStorePayment,
  getStorePayment,
  payStoreOrderWithCard,
  payStoreOrderWithPix,
  type StoreCard,
  type StorePayerRequest,
  type StorePayment,
  type StorePix,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { storeErrorMessage } from '../../errors'
import type { PayerErrors } from './payer'

/**
 * PaymentStatus is where the payment block stands: not asked yet, being read,
 * not offered (the store takes no online payment now: the server answered
 * nothing is due or online payment is off), failed (the read itself failed,
 * so a retry may help) or online payment (ADR 0039). There is no other way to
 * pay since ADR 0048.
 */
export type PaymentStatus = 'idle' | 'loading' | 'notOffered' | 'failed' | 'online'

/**
 * PayerInput is what the payment step typed: the name, and the CPF without its
 * mask. The CPF is never kept past the call. With `useOrderDocument` the CPF
 * is left out and Asaas gets the order's own document (ADR 0042).
 */
export interface PayerInput {
  name: string
  cpf: string
  useOrderDocument: boolean
}

/** CheckOutcome is what one poll found: the payment is on the order, or how long to wait before asking again. */
export interface CheckOutcome {
  recorded: boolean
  /** waitSeconds is a `Retry-After` or a throttled read: ask no sooner than this. */
  waitSeconds?: number
}

/** throttledWaitSeconds is how long a poll waits after the server skipped its read for asking too often (at most 10 a minute). */
const throttledWaitSeconds = 10
/** rateLimitedWaitSeconds is the wait of a 429 that sent no Retry-After. */
const rateLimitedWaitSeconds = 30

const providerDown = 'Não foi possível abrir o pagamento agora. Tente de novo em instantes.'

/** payErrorWords are the sentences of the payment step's problems, by code (docs/product/design-document.md, Changes to the store page). */
const payErrorWords: Partial<Record<string, string>> = {
  provider_unavailable: providerDown,
  amount_changed: 'O valor do pedido mudou. Confira e tente de novo.',
}

/**
 * fieldWords are the pt-BR messages of the payer fields, whatever the server's
 * own wording. A refused `useOrderDocument` (the order has none after all) asks
 * for the CPF the client types, which the panel shows again.
 */
const fieldWords: Record<string, [keyof PayerErrors, string]> = {
  name: ['name', 'Informe o nome de quem paga.'],
  cpf: ['cpf', 'Confira o CPF.'],
  useOrderDocument: ['cpf', 'Informe o CPF de quem paga.'],
}

/**
 * usePaymentStore backs the online payment block of the confirmation, the
 * tracking page and (for 10.10) Minhas encomendas. It reads what is due and
 * how to pay it from the API; it adds no amount, installment or date up. The
 * tracking token is passed in for each call and never kept. The payer's CPF
 * only travels in the request body: it is not state, not storage and not a
 * URL (ADR 0039 section 11).
 */
export const usePaymentStore = defineStore('payment', () => {
  const status = ref<PaymentStatus>('idle')
  const payment = shallowRef<StorePayment | null>(null)
  const pix = shallowRef<StorePix | null>(null)
  const card = shallowRef<StoreCard | null>(null)
  /** busy is the call in flight, so a double tap sends one request. */
  const busy = ref<'pix' | 'card' | null>(null)
  const error = ref<string | null>(null)
  const fieldErrors = ref<PayerErrors>({})
  /** received is what the page saw paid: "Sinal recebido!" or "Pagamento recebido!". It outlives the reload that follows. */
  const received = ref<'deposit' | 'balance' | null>(null)
  let reads = 0

  /** online is true while the page shows the online block: payment is open, or a payment was just received. */
  const online = computed(() => status.value === 'online' || received.value !== null)
  /** notOffered is true when the store offers no way to pay now: the page then shows the amounts and "Falar com a loja". */
  const notOffered = computed(() => status.value === 'notOffered' && received.value === null)
  /** failed is true when the block could not be read (no connection, a server error): the page says so and offers "Tentar de novo". */
  const failed = computed(() => status.value === 'failed' && received.value === null)

  function clearProblem(): void {
    error.value = null
    fieldErrors.value = {}
  }

  /**
   * load reads the block for a tracking token. A page with no token (a
   * replayed order, the client area) offers nothing to pay, and neither does
   * a 404 (the server's online payments are off) or an answer with nothing
   * due: that is `notOffered`. Any other failure is `failed`, which a retry
   * may mend. Either way a payment screen that cannot load never hides the
   * order.
   */
  async function load(token: string | null): Promise<void> {
    reads += 1
    const mine = reads
    clearProblem()
    if (token === null) {
      status.value = 'notOffered'
      payment.value = null
      return
    }
    if (status.value !== 'online') status.value = 'loading'
    try {
      const block = await getStorePayment(api, token)
      if (mine !== reads) return
      payment.value = block
      pix.value = block.pix
      card.value = block.card
      status.value = block.enabled && block.due !== null ? 'online' : 'notOffered'
    } catch (failure) {
      if (mine !== reads) return
      payment.value = null
      status.value = failure instanceof ApiError && failure.status === 404 ? 'notOffered' : 'failed'
    }
  }

  /** reset forgets the block, so a screen that waits before reading never shows the order before. */
  function reset(): void {
    reads += 1
    status.value = 'idle'
    payment.value = null
    pix.value = null
    card.value = null
    busy.value = null
    received.value = null
    clearProblem()
  }

  function body(payer: PayerInput): StorePayerRequest {
    const chargeId = payment.value?.due?.chargeId
    // Exactly one of the typed CPF and the order's own document goes (StorePayerRequest).
    return { name: payer.name.trim(), useOrderDocument: payer.useOrderDocument, ...(payer.useOrderDocument ? {} : { cpf: payer.cpf }), ...(chargeId === undefined ? {} : { chargeId }) }
  }

  /** refuse words a failed payment call and, when the block is no longer valid, reads it again. */
  async function refuse(failure: unknown, token: string): Promise<void> {
    if (!(failure instanceof ApiError)) throw failure
    if (failure.code === 'invalid') {
      for (const issue of failure.fieldIssues) {
        const field = fieldWords[issue.field]
        if (field === undefined) continue
        fieldErrors.value = { ...fieldErrors.value, [field[0]]: field[1] }
      }
      if (Object.keys(fieldErrors.value).length === 0) error.value = failure.fieldIssues[0]?.message ?? failure.title
      return
    }
    if (failure.code === 'online_payment_off' || failure.code === 'below_minimum') {
      // The block may have changed under the client: show what it is now. When
      // it still offers payment, the server refused this one try (the store
      // function would not record it), so say so rather than re-show the form
      // with no word (step 10.11).
      await load(token)
      if (status.value === 'online') error.value = providerDown
      return
    }
    // Read the block again first: reading clears the problem, and the sentence must outlive it.
    if (failure.code === 'amount_changed') await load(token)
    error.value = storeErrorMessage(failure, payErrorWords)
  }

  /** payWithPix asks for a Pix code for what is due and keeps it; it resolves whether the code is shown. */
  async function payWithPix(token: string, payer: PayerInput): Promise<boolean> {
    if (busy.value !== null) return false
    clearProblem()
    busy.value = 'pix'
    try {
      pix.value = await payStoreOrderWithPix(api, token, body(payer))
      return true
    } catch (failure) {
      await refuse(failure, token)
      return false
    } finally {
      busy.value = null
    }
  }

  /** payWithCard asks for the Asaas page of a card payment in `installments`; it resolves the payment, or null when it was refused. */
  async function payWithCard(token: string, payer: PayerInput, installments: number): Promise<StoreCard | null> {
    if (busy.value !== null) return null
    clearProblem()
    busy.value = 'card'
    try {
      const made = await payStoreOrderWithCard(api, token, { ...body(payer), installments })
      card.value = made
      return made
    } catch (failure) {
      await refuse(failure, token)
      return null
    } finally {
      busy.value = null
    }
  }

  /**
   * check asks whether the pending payment was seen. When the order has it,
   * the block is read again and `received` says what was paid. A 429 or a
   * throttled read only asks the caller to wait; any other failure waits too,
   * so a poll never turns into an error on the page.
   */
  async function check(token: string): Promise<CheckOutcome> {
    const kind = payment.value?.due?.kind ?? null
    try {
      const found = await checkStorePayment(api, token)
      if (found.recorded) {
        received.value = kind ?? 'balance'
        pix.value = null
        card.value = null
        await load(token)
        return { recorded: true }
      }
      return found.throttled ? { recorded: false, waitSeconds: throttledWaitSeconds } : { recorded: false }
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 429) return { recorded: false, waitSeconds: failure.retryAfterSeconds ?? rateLimitedWaitSeconds }
      return { recorded: false }
    }
  }

  /** chooseAnotherWay drops the pending card or Pix on screen, so the client may pick again. The server keeps its open payment until it expires. */
  function chooseAnotherWay(): void {
    pix.value = null
    card.value = null
    clearProblem()
  }

  return { status, payment, pix, card, busy, error, fieldErrors, received, online, notOffered, failed, load, reset, payWithPix, payWithCard, check, chooseAnotherWay }
})
