import { ApiError, getStoreKit, type LineRequest, quoteStoreOrder, type StoreKit, type StoreKitItem, type StoreQuote } from '@encomendo/api'
import { missingOptions, type OptionPick } from '@encomendo/storefront'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api, callOptions } from '../../api'
import { storeErrorMessage } from '../../errors'
import { useCartStore } from '../../stores/cart'
import { usePageStore } from '../../stores/page'

/** KitStatus is where reading one kit stands. */
export type KitStatus = 'idle' | 'loading' | 'ready' | 'not_found' | 'failed'

/**
 * useKitStore backs the kit detail: the kit, the swaps and the options the
 * client chose, and the price the server quotes for them. The page never
 * adds a price: a swap shows the alternative's `kitPrice` until the quote of
 * the whole choice arrives.
 */
export const useKitStore = defineStore('kit', () => {
  const status = ref<KitStatus>('idle')
  const kit = shallowRef<StoreKit | null>(null)
  const error = ref<string | null>(null)
  const swaps = ref<{ itemId: string; withItemId: string }[]>([])
  const picks = ref<OptionPick[]>([])
  const quote = shallowRef<StoreQuote | null>(null)
  /** swapping is the kit item whose "Trocar" sheet is open. */
  const swapping = ref<string | null>(null)
  const added = ref(false)
  let quoteRead = 0

  const swappingItem = computed<StoreKitItem | null>(() => kit.value?.items.find((item) => item.itemId === swapping.value) ?? null)

  const complete = computed(() => kit.value?.items.every((item) => missingOptions(item.itemId, item.options, picks.value).length === 0) ?? false)

  /** missingNames are the required options with no choice yet, which "Calcular frete" waits for ("Escolha {opção} para calcular o frete."). */
  const missingNames = computed(() => [...new Set(kit.value?.items.flatMap((item) => missingOptions(item.itemId, item.options, picks.value).map((option) => option.name)) ?? [])])

  /** price is the kit's price with what the client chose, from the server; undefined shows the kit's own price. */
  const price = computed(() => {
    const swap = swaps.value.length === 1 ? swaps.value[0] : undefined
    const alternative = swap === undefined ? undefined : kit.value?.items.find((item) => item.itemId === swap.itemId)?.alternatives.find((candidate) => candidate.itemId === swap.withItemId)
    if (quote.value !== null) return quote.value.lines[0]?.price ?? quote.value.total
    return alternative?.kitPrice
  })

  /** load shows one kit: from the catalog already read, or from the API for a link to a kit the filter hides. */
  async function load(kitId: string): Promise<void> {
    status.value = 'loading'
    error.value = null
    swaps.value = []
    picks.value = []
    quote.value = null
    swapping.value = null
    added.value = false
    const known = usePageStore().catalog?.kits.find((candidate) => candidate.id === kitId)
    if (known !== undefined) {
      kit.value = known
      status.value = 'ready'
      return
    }
    try {
      kit.value = await getStoreKit(api, kitId, callOptions())
      status.value = 'ready'
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      kit.value = null
      status.value = failure.code === 'not_found' || failure.code === 'not_on_store' ? 'not_found' : 'failed'
      error.value = status.value === 'failed' ? storeErrorMessage(failure) : null
    }
  }

  /** line is the kit as the client chose it, or null while a required option has no choice. */
  const line = computed<LineRequest | null>(() => {
    if (kit.value === null || !complete.value) return null
    const next: LineRequest = { kitId: kit.value.id }
    if (swaps.value.length > 0) next.swaps = swaps.value
    if (picks.value.length > 0) next.options = picks.value
    return next
  })

  /** requote asks the server for the price of the kit with the swaps and the options chosen so far. */
  async function requote(): Promise<void> {
    const mine = ++quoteRead
    const body = line.value
    if (body === null || (swaps.value.length === 0 && picks.value.length === 0)) {
      quote.value = null
      return
    }
    try {
      const next = await quoteStoreOrder(api, { lines: [body], handover: 'pickup' }, callOptions())
      if (mine === quoteRead) quote.value = next
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // The sheet's own difference still shows; the price block keeps the last quote.
    }
  }

  function changedChoice(): void {
    added.value = false
    quote.value = null
    void requote()
  }

  /** swapTo swaps a kit item for one of its alternatives. */
  function swapTo(itemId: string, withItemId: string): void {
    swaps.value = [...swaps.value.filter((swap) => swap.itemId !== itemId), { itemId, withItemId }]
    swapping.value = null
    changedChoice()
  }

  /** backToOriginal undoes the swap of a kit item. */
  function backToOriginal(itemId: string): void {
    swaps.value = swaps.value.filter((swap) => swap.itemId !== itemId)
    swapping.value = null
    changedChoice()
  }

  /** choose records the client's choice of an option, replacing an earlier choice of the same option. */
  function choose(pick: OptionPick): void {
    picks.value = [...picks.value.filter((other) => !(other.itemId === pick.itemId && other.optionId === pick.optionId)), pick]
    changedChoice()
  }

  /** addToOrder puts the kit, with its swaps and options, in the cart. */
  function addToOrder(): void {
    if (kit.value === null) return
    useCartStore().addKit(kit.value, swaps.value, picks.value)
    added.value = true
  }

  return { status, kit, error, swaps, picks, quote, swapping, swappingItem, added, complete, missingNames, line, price, load, swapTo, backToOriginal, choose, addToOrder }
})
