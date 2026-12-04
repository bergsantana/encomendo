import { ApiError, type LineRequest, quoteStoreShipping, type StoreShippingPick, type StoreShippingQuote } from '@encomendo/api'
import { cepErrorWords, normalizeCep, type ShippingView } from '@encomendo/storefront'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api, callOptions } from '../api'
import { waitFor } from '../errors'
import { createTabStorage, type TabStorage } from '../storage'

/** Slot is where one place asking "Calcular frete" stands: the cart (Seu pedido and Finalizar) or the open detail page. */
interface Slot {
  loading: boolean
  error: string | null
  result: StoreShippingQuote | null
  /** key is the CEP and the lines the result answers, so a change of either makes it stale. */
  key: string | null
  /** reask says options were on screen when the cart's lines changed, so Seu pedido and Finalizar ask them again. */
  reask: boolean
}

const emptySlot = (): Slot => ({ loading: false, error: null, result: null, key: null, reask: false })

/** gone is what the client reads when the option they chose is not offered any more. */
export const optionGoneWords = 'Esta opção de frete não está mais disponível. Escolha outra.'
const cepChangedWords = 'O CEP mudou. Escolha o frete de novo.'
const linesChangedWords = 'Seu pedido mudou. Escolha o frete de novo.'
const failedWords = 'Não foi possível calcular o frete agora. Tente de novo.'

type Place = 'cart' | 'detail'

/** keyOf names what a quote answers: the destination and the lines. */
function keyOf(cep: string, lines: LineRequest[]): string {
  return `${cep}|${JSON.stringify(lines)}`
}

/**
 * useShippingStore holds "Calcular frete" for the page (ADR 0038): the CEP the
 * client typed, the options the server answered for the cart and for the open
 * detail page, and the option the client chose. The page never adds a frete up
 * or sends a price: it sends the option's id, and the server prices it again.
 * The CEP alone lives in this tab's sessionStorage, so Seu pedido, Finalizar
 * and a detail page share it; the options and the choice are in memory only.
 */
export const useShippingStore = defineStore('shipping', () => {
  const cep = ref('')
  const cepError = ref<string | null>(null)
  const chosenId = ref<string | null>(null)
  const notice = ref<string | null>(null)
  const cart = shallowRef<Slot>(emptySlot())
  const detail = shallowRef<Slot>(emptySlot())

  let storage: TabStorage | null = null
  const generation: Record<Place, number> = { cart: 0, detail: 0 }

  /** digits is the CEP as the API takes it. */
  const digits = computed(() => normalizeCep(cep.value))
  /** pick is what the cart's quote sends so its total carries the chosen frete; null until an option is chosen for a whole CEP. */
  const pick = computed<StoreShippingPick | null>(() => (chosenId.value === null || digits.value.length !== 8 ? null : { cep: digits.value, optionId: chosenId.value }))

  /** open loads this tab's CEP of one store. */
  function open(slug: string): void {
    storage = createTabStorage(slug)
    cep.value = storage.read<string>('cep') ?? ''
  }

  function slotOf(place: Place): Slot {
    return place === 'cart' ? cart.value : detail.value
  }

  function put(place: Place, next: Slot): void {
    if (place === 'cart') cart.value = next
    else detail.value = next
  }

  /** setCep records the CEP as typed. A different one makes every answer and the choice stale: the options asked for another place. */
  function setCep(text: string): void {
    const changed = normalizeCep(text) !== digits.value
    cep.value = text
    cepError.value = null
    storage?.write('cep', text)
    if (!changed) return
    notice.value = chosenId.value === null ? null : cepChangedWords
    chosenId.value = null
    cart.value = emptySlot()
    detail.value = emptySlot()
    generation.cart += 1
    generation.detail += 1
  }

  /** choose records the option the client picked. */
  function choose(optionId: string): void {
    chosenId.value = optionId
    notice.value = null
  }

  /** dropChoice forgets the chosen option, with a line saying why when the client needs to know. */
  function dropChoice(words: string | null = null): void {
    chosenId.value = null
    notice.value = words
  }

  /**
   * forgetCart drops the cart's options and its chosen frete when the cart's
   * lines change, wherever they changed (an item page too): they priced other
   * lines. `tell` says the line the client reads, which an emptied cart (an
   * order just placed) does not need.
   */
  function forgetCart(tell: boolean): void {
    const asked = cart.value.result !== null || cart.value.loading || cart.value.reask
    generation.cart += 1
    cart.value = { ...emptySlot(), reask: asked }
    if (chosenId.value === null) return
    chosenId.value = null
    notice.value = tell ? linesChangedWords : null
  }

  /** resetDetail forgets what the detail page asked, for the next item or kit. */
  function resetDetail(): void {
    generation.detail += 1
    detail.value = emptySlot()
  }

  /** fresh says the place already holds the answer for these lines and this CEP. */
  function fresh(place: Place, lines: LineRequest[]): boolean {
    const slot = slotOf(place)
    return slot.result !== null && slot.key === keyOf(digits.value, lines)
  }

  /**
   * calculate asks the server for the options to the typed CEP. It resolves
   * false when the CEP is not 8 digits (the message is next to the field) or
   * the call failed. A chosen option the new answer no longer offers is dropped,
   * with the line the client reads.
   */
  async function calculate(place: Place, lines: LineRequest[]): Promise<boolean> {
    if (digits.value.length !== 8) {
      cepError.value = cepErrorWords
      return false
    }
    cepError.value = null
    const mine = ++generation[place]
    const key = keyOf(digits.value, lines)
    put(place, { ...slotOf(place), loading: true, error: null, reask: false })
    try {
      const result = await quoteStoreShipping(api, { lines, cep: digits.value }, callOptions())
      if (mine !== generation[place]) return false
      put(place, { loading: false, error: null, result, key, reask: false })
      if (place === 'cart' && chosenId.value !== null && !result.options.some((option) => option.id === chosenId.value)) dropChoice(optionGoneWords)
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== generation[place]) return false
      // A bad CEP is said next to the field; any other refusal has no field to say it, so the failure words show.
      const aboutCep = failure.code === 'invalid' && failure.fieldIssues.some((issue) => issue.field === 'cep')
      if (aboutCep) cepError.value = cepErrorWords
      put(place, { loading: false, error: aboutCep ? null : failedWordsOf(failure), result: null, key: null, reask: false })
      return false
    }
  }

  function failedWordsOf(failure: ApiError): string {
    if (failure.code === 'rate_limited') return `Muitas consultas de frete. Tente de novo em ${waitFor(failure.retryAfterSeconds)}.`
    return failedWords
  }

  /** view is what "Calcular frete" shows for a place; `blocked` is the reason a detail page cannot ask yet. */
  function view(place: Place, blocked: string | null = null): ShippingView {
    const slot = slotOf(place)
    return {
      cep: cep.value,
      loading: slot.loading,
      cepError: cepError.value,
      error: slot.error,
      result: slot.result,
      chosenId: place === 'cart' ? chosenId.value : null,
      notice: place === 'cart' ? notice.value : null,
      blocked,
    }
  }

  return { cep, cepError, chosenId, notice, cart, detail, digits, pick, open, setCep, choose, dropChoice, forgetCart, resetDetail, fresh, calculate, view }
})
