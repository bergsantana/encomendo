import {
  ApiError,
  type LineRequest,
  newIdempotencyKey,
  placeStoreOrder,
  quoteStoreOrder,
  type StoreAddressInput,
  type StoreMeasurementInput,
  type StoreOrderRequest,
  type StorePlacedOrder,
  type StoreQuote,
} from '@encomendo/api'
import { minimumWords } from '@encomendo/storefront'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef, watch } from 'vue'

import { api, callOptions, clientSession } from '../api'
import { storeErrorMessage, waitFor } from '../errors'
import { createTabStorage, type TabStorage } from '../storage'
import { usePageStore } from './page'
import { optionGoneWords, useShippingStore } from './shipping'

/** quoteDelayMs is how long the cart waits after a change before it asks for a new quote. */
export const quoteDelayMs = 300

/** maxQuantity is the most of one loose item a line takes (the API refuses more). */
const maxQuantity = 99

/** Handover is how the client gets the order: "Retirar na loja" or "Entrega". */
export type Handover = 'pickup' | 'delivery'

/** CartEntry is one line of the cart: what the API takes, and the name the page shows when the line goes wrong. */
export interface CartEntry {
  name: string
  line: LineRequest
}

/** Confirmation is what "Pedido feito" shows. It is kept in sessionStorage so a reload still shows the link. */
export interface Confirmation {
  placed: StorePlacedOrder
  /** email is where the client asked for the confirmation; empty when none was typed. */
  email: string
  /** signedIn says the order went to a client account when it was placed. */
  signedIn: boolean
  /** name is the contact name typed on Finalizar, to prefill "Nome de quem paga". Never the CPF or CNPJ: Finalizar sends it and nothing keeps it or answers it back (ADR 0042). */
  name?: string
  /** orderDocument says the order keeps the CPF or CNPJ typed on Finalizar, so the payment step may offer "Usar o CPF/CNPJ informado no pedido". A flag only, never the document. */
  orderDocument?: boolean
  /** handover is how the order was to be received; absent in a confirmation kept before the frete existed. */
  handover?: Handover
}

/** PlaceInput is what the Finalizar form adds to the cart: who the client is and where to deliver. */
export interface PlaceInput {
  contact: StoreOrderRequest['contact']
  address?: StoreAddressInput
  /** website is the honeypot: no person fills it. Sent only when something is in it. */
  website?: string
  /** measurement is the client's "Aceitar" of the measuring notice and the arrival kept with it; left out for "Recusar" and for no answer (ADR 0043). */
  measurement?: StoreMeasurementInput
  /** whatsappNews is the client's checked box "Quero receber novidades da loja pelo WhatsApp", sent only when checked and only while the page asks it; an unchecked box sends nothing and is never a stop (ADR 0043, phase 5). */
  whatsappNews?: true
}

interface SavedCart {
  entries: CartEntry[]
  handover: Handover
  /** seen is the total and date the client last saw, to notice a price that moved while they were away. */
  seen: { totalCents: number; readyBy: string } | null
}

/**
 * Attempt is one try at "Fazer pedido": its Idempotency-Key and a SHA-256 of
 * the request body. Only these two reach sessionStorage; the body, with the
 * client's name, WhatsApp and address, stays in memory.
 */
interface Attempt {
  key: string
  /** fingerprint is null where `crypto.subtle` does not exist (a plain-HTTP page); such an attempt is never stored. */
  fingerprint: string | null
}

/** fingerprintOf is the SHA-256 of a text as hex, or null when the browser has no `crypto.subtle`. */
async function fingerprintOf(text: string): Promise<string | null> {
  if (typeof crypto === 'undefined' || crypto.subtle === undefined) return null
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('')
}

const somethingChanged = 'Algo mudou no seu pedido. Confira o resumo e envie de novo.'
/** belowMinimumWords is the refusal when the server sent no quote to name the minimum from: the amount is the server's, so it is not written here. */
const belowMinimumWords = 'O pedido mínimo não foi atingido.'

/**
 * useCartStore is the client's order in progress: the lines, the handover and
 * the server's quote of them. The quote is asked on every change, debounced
 * 300 ms; the page never adds a price up. The cart is kept in this tab's
 * sessionStorage per store, never in localStorage (docs/plans/m7-code-design.md, 6.3).
 */
export const useCartStore = defineStore('cart', () => {
  const shipping = useShippingStore()
  const entries = ref<CartEntry[]>([])
  const handover = ref<Handover>('pickup')
  const quote = shallowRef<StoreQuote | null>(null)
  const quoting = ref(false)
  const quoteError = ref<string | null>(null)
  /** changed says the price or the date moved since the client last saw them. */
  const changed = ref(false)
  /** unavailable holds the indexes of the lines the store no longer offers. */
  const unavailable = ref<number[]>([])
  const confirmation = shallowRef<Confirmation | null>(null)
  const submitting = ref(false)
  const placeError = ref<string | null>(null)
  const fieldErrors = ref<Record<string, string>>({})

  let storage: TabStorage | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let generation = 0
  let seen: SavedCart['seen'] = null
  let attempt: Attempt | null = null
  /** attemptBody is the body of the attempt, in memory only: the fingerprint is what a restored attempt is compared by. */
  let attemptBody = ''

  const lines = computed<LineRequest[]>(() => entries.value.map((entry) => entry.line))
  /** shippingPick is the frete option the client chose, sent so the quote's total carries it; only a delivery has one. */
  const shippingPick = computed(() => (handover.value === 'delivery' ? shipping.pick : null))
  const empty = computed(() => entries.value.length === 0)
  const unavailableNames = computed(() => unavailable.value.flatMap((index) => entries.value[index]?.name ?? []))
  /** count is how many items the cart holds, as the bar says it. */
  const count = computed(() => {
    if (quote.value !== null) return quote.value.lines.reduce((sum, line) => sum + line.items.reduce((inner, item) => inner + item.quantity, 0), 0)
    return entries.value.reduce((sum, entry) => sum + (entry.line.quantity ?? 1), 0)
  })
  /** quoteMatches is true when the quote is current for every line, so line i of the quote is cart line i. */
  const quoteMatches = computed(() => quote.value !== null && !quoting.value && quote.value.lines.length === entries.value.length)

  function persist(): void {
    storage?.write('cart', { entries: entries.value, handover: handover.value, seen } satisfies SavedCart)
  }

  /** open loads the cart and the confirmation of one store from this tab, and asks for the quote of what was left. */
  async function open(slug: string): Promise<void> {
    storage = createTabStorage(slug)
    const saved = storage.read<SavedCart>('cart')
    entries.value = saved?.entries ?? []
    handover.value = saved?.handover ?? 'pickup'
    seen = saved?.seen ?? null
    confirmation.value = storage.read<Confirmation>('confirmation')
    attempt = storage.read<Attempt>('attempt')
    quote.value = null
    changed.value = false
    unavailable.value = []
    if (entries.value.length > 0) await requestQuote(true)
  }

  /** touch runs after every change the client makes: the old answer is stale and a new quote is on its way. */
  function touch(): void {
    changed.value = false
    unavailable.value = []
    quoteError.value = null
    persist()
    window.clearTimeout(timer)
    generation += 1
    if (entries.value.length === 0) {
      quote.value = null
      quoting.value = false
      seen = null
      persist()
      return
    }
    quoting.value = true
    timer = setTimeout(() => void requestQuote(false), quoteDelayMs)
  }

  /** requestQuote asks for the quote now. `reopened` is true for a cart read back from the tab, where a moved price is news. */
  async function requestQuote(reopened: boolean): Promise<void> {
    const mine = ++generation
    quoting.value = true
    quoteError.value = null
    try {
      const next = await quoteStoreOrder(api, { lines: lines.value, handover: handover.value, ...(shippingPick.value === null ? {} : { shipping: shippingPick.value }) }, callOptions())
      if (mine !== generation) return
      if (next.shippingGone === true) shipping.dropChoice(optionGoneWords)
      if (reopened && seen !== null && (seen.totalCents !== next.total.cents || seen.readyBy !== next.readyBy)) changed.value = true
      seen = { totalCents: next.total.cents, readyBy: next.readyBy }
      quote.value = next
      persist()
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== generation) return
      if (failure.code === 'not_on_store') unavailable.value = lineIndexes(failure)
      else {
        // No quote is better than a stale one: "Fazer pedido" must not send the total of an earlier cart.
        quote.value = null
        quoteError.value = storeErrorMessage(failure)
      }
    } finally {
      if (mine === generation) quoting.value = false
    }
  }

  /** retryQuote asks again after a failed quote. */
  function retryQuote(): Promise<void> {
    return requestQuote(false)
  }

  function sameOptions(left: LineRequest, right: LineRequest): boolean {
    return JSON.stringify(left.options ?? []) === JSON.stringify(right.options ?? [])
  }

  /** addKit puts one kit, with its swaps and chosen options, in the cart. */
  function addKit(kit: { id: string; name: string }, swaps: { itemId: string; withItemId: string }[], options: { itemId: string; optionId: string; choiceId: string }[]): void {
    const line: LineRequest = { kitId: kit.id }
    if (swaps.length > 0) line.swaps = swaps
    if (options.length > 0) line.options = options
    dismissConfirmation()
    entries.value = [...entries.value, { name: kit.name, line }]
    touch()
  }

  /** addItem puts loose items in the cart; the same item with the same options is one line. */
  function addItem(item: { id: string; name: string }, options: { itemId: string; optionId: string; choiceId: string }[] = [], quantity = 1): void {
    const line: LineRequest = { itemId: item.id, quantity }
    if (options.length > 0) line.options = options
    dismissConfirmation()
    const same = entries.value.findIndex((entry) => entry.line.itemId === item.id && sameOptions(entry.line, line))
    const found = entries.value[same]
    if (found === undefined) {
      entries.value = [...entries.value, { name: item.name, line }]
    } else {
      const merged = Math.min(maxQuantity, (found.line.quantity ?? 1) + quantity)
      entries.value = entries.value.map((entry, index) => (index === same ? { ...entry, line: { ...entry.line, quantity: merged } } : entry))
    }
    touch()
  }

  /** setItemQuantity sets the quantity of an item's line with no options; 0 removes it. */
  function setItemQuantity(item: { id: string; name: string }, quantity: number): void {
    const index = entries.value.findIndex((entry) => entry.line.itemId === item.id && (entry.line.options ?? []).length === 0)
    if (index < 0) {
      if (quantity > 0) addItem(item, [], Math.min(quantity, maxQuantity))
      return
    }
    if (quantity <= 0) {
      removeLine(index)
      return
    }
    entries.value = entries.value.map((entry, at) => (at === index ? { ...entry, line: { ...entry.line, quantity: Math.min(quantity, maxQuantity) } } : entry))
    touch()
  }

  /** takeOne removes one of an item from its last line; an item with options has several lines. */
  function takeOne(itemId: string): void {
    const index = entries.value.findLastIndex((entry) => entry.line.itemId === itemId)
    const found = entries.value[index]
    if (found === undefined) return
    const left = (found.line.quantity ?? 1) - 1
    if (left <= 0) {
      removeLine(index)
      return
    }
    entries.value = entries.value.map((entry, at) => (at === index ? { ...entry, line: { ...entry.line, quantity: left } } : entry))
    touch()
  }

  /** itemQuantity is how many of an item are in the cart, across lines. */
  function itemQuantity(itemId: string): number {
    return entries.value.reduce((sum, entry) => sum + (entry.line.itemId === itemId ? (entry.line.quantity ?? 1) : 0), 0)
  }

  /** itemReadyNow is the quote's "Pronta entrega" for an item's line, while the quote is current. */
  function itemReadyNow(itemId: string): boolean {
    const current = quote.value
    if (current === null || !quoteMatches.value) return false
    const index = entries.value.findIndex((entry) => entry.line.itemId === itemId)
    return current.lines[index]?.items[0]?.readyNow === true
  }

  /** removeLine takes one line out; the quote loses its line at once so the others keep their places while it is asked again. */
  function removeLine(index: number): void {
    entries.value = entries.value.filter((_, at) => at !== index)
    const current = quote.value
    if (current !== null) quote.value = { ...current, lines: current.lines.filter((_, at) => at !== index) }
    touch()
  }

  // Other lines make the frete options and the chosen one stale, wherever the
  // lines changed (an item or kit page too): the frete goes until it is
  // chosen again for the new lines.
  watch(
    () => JSON.stringify(lines.value),
    () => shipping.forgetCart(entries.value.length > 0),
  )

  // A new choice, or none, changes the total: the quote follows it.
  watch(
    () => JSON.stringify(shippingPick.value),
    () => {
      if (entries.value.length > 0) touch()
    },
  )

  /** setHandover changes "Retirar na loja" or "Entrega"; the quote follows because a delivery says the frete is to agree. */
  function setHandover(next: Handover): void {
    if (handover.value === next) return
    handover.value = next
    touch()
  }

  /** acknowledge says the client saw the changed price or date and went on. */
  function acknowledge(): void {
    changed.value = false
  }

  function clearOrder(): void {
    entries.value = []
    quote.value = null
    seen = null
    forgetAttempt()
    unavailable.value = []
    changed.value = false
    storage?.remove('cart')
  }

  /** forgetAttempt drops the key and the fingerprint: the next send is a new action. */
  function forgetAttempt(): void {
    attempt = null
    attemptBody = ''
    storage?.remove('attempt')
  }

  /**
   * keyFor is the Idempotency-Key of a body: the one kept for an attempt with
   * the same body, otherwise a new one. The body itself is compared by its
   * fingerprint, so a restored attempt needs nothing personal in storage.
   */
  async function keyFor(text: string): Promise<string> {
    const fingerprint = await fingerprintOf(text)
    const same = attempt !== null && (fingerprint === null ? attempt.fingerprint === null && attemptBody === text : attempt.fingerprint === fingerprint)
    const next: Attempt = same && attempt !== null ? attempt : { key: newIdempotencyKey(), fingerprint }
    attempt = next
    attemptBody = text
    if (next.fingerprint !== null) storage?.write('attempt', next)
    return next.key
  }

  /**
   * place sends the order. The Idempotency-Key is made once for a body and
   * sent again, unchanged, while the body stays the same, so a retry after a
   * dropped connection answers the first result instead of a second order. A
   * body that changed (the quote moved) is a new action and gets a new key.
   */
  async function place(input: PlaceInput): Promise<boolean> {
    const current = quote.value
    if (current === null || submitting.value) return false
    const body: StoreOrderRequest = {
      lines: lines.value,
      handover: handover.value,
      contact: input.contact,
      // `checkout` is what the client saw: "Fazer pedido e pagar" or not. The server answers `store_quote_changed` when it would decide otherwise now (ADR 0046).
      expected: { totalCents: current.total.cents, readyBy: current.readyBy, checkout: current.checkout !== undefined },
      // The option's id, never a price: the server prices the frete again (ADR 0038). It must be for the CEP the address names.
      ...(shippingPick.value === null || input.address?.cep !== shippingPick.value.cep ? {} : { shippingOptionId: shippingPick.value.optionId }),
      ...(input.address === undefined ? {} : { address: input.address }),
      ...(input.website === undefined || input.website === '' ? {} : { website: input.website }),
      ...(input.measurement === undefined ? {} : { measurement: input.measurement }),
      ...(input.whatsappNews === true ? { whatsappNews: true } : {}),
    }
    submitting.value = true
    placeError.value = null
    fieldErrors.value = {}
    try {
      const key = await keyFor(JSON.stringify(body))
      const placed = await placeStoreOrder(api, body, key, callOptions())
      confirmation.value = confirmationOf(placed, input.contact.email ?? '', input.contact.name)
      storage?.write('confirmation', confirmation.value)
      clearOrder()
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      refuse(failure)
      return false
    } finally {
      submitting.value = false
    }
  }

  function confirmationOf(placed: StorePlacedOrder, email: string, name: string): Confirmation {
    return { placed, email, signedIn: clientSession.current() !== null, name, // Finalizar requires the document and the order keeps it (ADR 0042), so every order placed here has one.
      orderDocument: true, handover: handover.value }
  }

  /** refreshShippingOptions asks the options again after the server refused a frete: the list on screen may carry old prices. */
  function refreshShippingOptions(hadChoice: boolean): void {
    if (hadChoice) void shipping.calculate('cart', lines.value)
  }

  function refuse(failure: ApiError): void {
    const hadPick = shippingPick.value !== null
    if (failure.code === 'store_quote_changed') {
      forgetAttempt()
      if (failure.quote !== undefined) {
        quote.value = failure.quote
        seen = { totalCents: failure.quote.total.cents, readyBy: failure.quote.readyBy }
        persist()
      }
      changed.value = true
      placeError.value = somethingChanged
      if (failure.quote?.shippingGone === true) shipping.dropChoice(optionGoneWords)
      refreshShippingOptions(hadPick)
    } else if (failure.code === 'below_minimum') {
      // Nothing was saved. The summary shows "O pedido mínimo é R$ 5,00." from the quote as it is now (ADR 0046).
      forgetAttempt()
      if (failure.quote !== undefined) {
        quote.value = failure.quote
        seen = { totalCents: failure.quote.total.cents, readyBy: failure.quote.readyBy }
        persist()
      }
      // The sentence also stands beside the button as an alert, so it is announced; the summary shows the same values.
      placeError.value = minimumWords(failure.quote ?? null) ?? belowMinimumWords
    } else if (failure.code === 'shipping_option_gone') {
      forgetAttempt()
      shipping.dropChoice(optionGoneWords)
      placeError.value = optionGoneWords
      refreshShippingOptions(hadPick)
    } else if (failure.code === 'store_not_taking_orders') {
      // Nothing was saved. The page turns "Fazer pedido e pagar" off and says the sentence beside it (ADR 0048).
      forgetAttempt()
      usePageStore().refuseOrders()
      placeError.value = null
    } else if (failure.code === 'not_on_store') {
      unavailable.value = lineIndexes(failure)
      placeError.value = somethingChanged
    } else if (failure.code === 'invalid') {
      fieldErrors.value = fieldsOf(failure)
      placeError.value = 'Confira os campos destacados.'
    } else if (failure.code === 'idempotency_key_reused') {
      forgetAttempt()
      placeError.value = 'Não foi possível enviar o pedido. Tente de novo.'
    } else {
      placeError.value = storeErrorMessage(failure, {
        rate_limited: `Muitos pedidos em pouco tempo. Tente de novo em ${waitFor(failure.retryAfterSeconds)} ou fale com a loja.`,
        conflict: 'Seu pedido ainda está sendo enviado. Tente de novo em instantes.',
      })
    }
  }

  /** dismissConfirmation forgets the confirmation of the last order: the client started another one. */
  function dismissConfirmation(): void {
    confirmation.value = null
    storage?.remove('confirmation')
  }

  return {
    entries,
    handover,
    quote,
    quoting,
    quoteError,
    changed,
    unavailable,
    unavailableNames,
    confirmation,
    submitting,
    placeError,
    fieldErrors,
    lines,
    empty,
    count,
    quoteMatches,
    open,
    retryQuote,
    addKit,
    addItem,
    setItemQuantity,
    takeOne,
    itemQuantity,
    itemReadyNow,
    removeLine,
    setHandover,
    acknowledge,
    place,
    dismissConfirmation,
  }
})

/** lineIndexes reads the cart lines a `not_on_store` refusal names, as "lines[2]". */
function lineIndexes(failure: ApiError): number[] {
  const indexes = failure.fieldIssues.flatMap((issue) => {
    const match = /^lines\[(\d+)\]/.exec(issue.field)
    return match?.[1] === undefined ? [] : [Number(match[1])]
  })
  return [...new Set(indexes)].sort((a, b) => a - b)
}

/** fieldsOf maps the API's field names to the form's: "contact.phone" is the field "phone", "contact.document.value" is "document", "address.cep" stays. */
function fieldsOf(failure: ApiError): Record<string, string> {
  const fields: Record<string, string> = {}
  for (const issue of failure.fieldIssues) fields[issue.field.replace(/^contact\./, '').replace(/^document\.(value|kind)$/, 'document')] ??= issue.message
  return fields
}
