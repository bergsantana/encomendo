<script setup lang="ts">
/**
 * MonteOSeuView is "Monte o seu" with the cart behind it: it lists the items,
 * opens the options sheet for an item that has client options, and puts
 * items in the cart. It is the `/monte` screen, and the home page shows it
 * directly when "Monte o seu" is the only section on.
 */
import type { StoreItem } from '@encomendo/api'
import { OptionsSheet, type OptionPick } from '@encomendo/storefront'
import { computed, ref } from 'vue'

import MonteOSeu from '../../../sections/MonteOSeu.vue'
import { useCartStore } from '../../../stores/cart'
import { usePageStore } from '../../../stores/page'

const page = usePageStore()
const cart = useCartStore()

const catalog = computed(() => page.catalog)
const quantities = computed(() => Object.fromEntries((catalog.value?.items ?? []).map((item) => [item.id, cart.itemQuantity(item.id)])))
const readyNow = computed(() => Object.fromEntries((catalog.value?.items ?? []).map((item) => [item.id, cart.itemReadyNow(item.id)])))

/** sheetItem is the item whose options the client is choosing. */
const sheetItem = ref<StoreItem | null>(null)
const picks = ref<OptionPick[]>([])

function openSheet(item: StoreItem): void {
  picks.value = []
  sheetItem.value = item
}

function add(item: StoreItem): void {
  if (item.options.length > 0) openSheet(item)
  else cart.addItem(item)
}

function change(item: StoreItem, quantity: number): void {
  const current = cart.itemQuantity(item.id)
  if (item.options.length === 0) {
    cart.setItemQuantity(item, quantity)
    return
  }
  // An item with options has one line per choice: "+" asks for another choice, "−" takes one off the last line.
  if (quantity > current) openSheet(item)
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
</script>

<template>
  <div>
    <p
      v-if="page.catalogLoading && catalog === null"
      role="status"
    >
      Carregando a loja…
    </p>
    <p
      v-else-if="page.error"
      role="alert"
    >
      {{ page.error }}
    </p>
    <MonteOSeu
      v-else-if="catalog"
      :items="catalog.items"
      :categories="catalog.categories"
      :words="page.words"
      :quantities="quantities"
      :ready-now="readyNow"
      :filtered="page.fitsValue !== null"
      @add="add"
      @change="change"
    />
    <OptionsSheet
      v-if="sheetItem"
      :item="sheetItem"
      :picks="picks"
      @choose="choose"
      @add="addWithOptions"
      @close="sheetItem = null"
    />
  </div>
</template>
