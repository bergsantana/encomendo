import type { StoreItem } from '@encomendo/api'
import type { OptionPick } from '@encomendo/storefront'
import { computed, ref } from 'vue'

import { useCartStore } from '../../stores/cart'
import { usePageStore } from '../../stores/page'
import { chooseWords, useDetailShipping } from '../shipping/useDetailShipping'

/**
 * useItemPicker puts catalog items in the cart from "Adicionar" and the
 * quantity stepper, and holds the options sheet for an item that has client
 * options and the item detail a card opens (`detailItem`). "Monte o seu"
 * (`/monte`) and the home page use it, so the item, its sheet and its detail
 * behave the same wherever an item card shows. The quantities and
 * "Pronta entrega" it returns are the cart's and the quote's, by item id.
 * `detailShipping` is "Calcular frete" for the item whose detail is open: one
 * of it, with no options, since the detail cannot choose them (the cart does).
 */
export function useItemPicker() {
  const page = usePageStore()
  const cart = useCartStore()

  const items = computed(() => page.catalog?.items ?? [])
  const quantities = computed(() => Object.fromEntries(items.value.map((item) => [item.id, cart.itemQuantity(item.id)])))
  const readyNow = computed(() => Object.fromEntries(items.value.map((item) => [item.id, cart.itemReadyNow(item.id)])))

  /** sheetItem is the item whose options the client is choosing. */
  const sheetItem = ref<StoreItem | null>(null)
  const picks = ref<OptionPick[]>([])

  /** detailItem is the item whose detail is open; it stays after "Adicionar" so the stepper shows. */
  const detailItem = ref<StoreItem | null>(null)

  const shipping = useDetailShipping(() => {
    const item = detailItem.value
    if (item === null) return { line: null, blocked: null }
    const required = item.options.filter((option) => option.required).map((option) => option.name)
    return { line: required.length === 0 ? { itemId: item.id, quantity: 1 } : null, blocked: chooseWords(required) }
  })

  function openDetail(item: StoreItem): void {
    detailItem.value = item
  }

  function closeDetail(): void {
    detailItem.value = null
  }

  function openSheet(item: StoreItem): void {
    picks.value = []
    sheetItem.value = item
  }

  function add(item: StoreItem): void {
    if (item.options.length > 0) openSheet(item)
    else cart.addItem(item)
  }

  function change(item: StoreItem, quantity: number): void {
    if (item.options.length === 0) {
      cart.setItemQuantity(item, quantity)
      return
    }
    // An item with options has one line per choice: "+" asks for another choice, "−" takes one off the last line.
    if (quantity > cart.itemQuantity(item.id)) openSheet(item)
    else cart.takeOne(item.id)
  }

  function choose(pick: OptionPick): void {
    picks.value = [...picks.value.filter((other) => !(other.itemId === pick.itemId && other.optionId === pick.optionId)), pick]
  }

  function addWithOptions(): void {
    if (sheetItem.value === null) return
    cart.addItem(sheetItem.value, picks.value)
    sheetItem.value = null
  }

  function closeSheet(): void {
    sheetItem.value = null
  }

  return { quantities, readyNow, sheetItem, picks, detailItem, add, change, choose, addWithOptions, closeSheet, openDetail, closeDetail, detailShipping: shipping }
}
