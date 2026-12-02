<script setup lang="ts">
/**
 * ItemBuyControls is how an item gets into the cart, on its card and in its
 * detail: "Adicionar" while none is in the cart, then "−", the quantity and
 * "+" (1 to 99). An item on request, hidden-priced-and-unavailable or with no
 * price (`priceLines(...).canBuy` false) draws nothing: it never reaches the
 * cart. `primary` makes "Adicionar" the screen's one main button (the detail);
 * on a card it stays secondary, because a list repeats it.
 */
import type { CatalogDisplay, StoreItem } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { priceLines } from '../priceDisplay'

const props = withDefaults(
  defineProps<{
    item: StoreItem
    /** quantity is how many are in the cart; 0 shows "Adicionar". */
    quantity: number
    display?: CatalogDisplay
    primary?: boolean
  }>(),
  { display: undefined, primary: false },
)

defineEmits<{
  add: []
  /** change carries the new quantity; 0 removes the item from the cart. */
  change: [quantity: number]
}>()

const maxQuantity = 99
const canBuy = computed(() => priceLines(props.item, props.display).canBuy)
</script>

<template>
  <div v-if="canBuy">
    <BaseButton
      v-if="quantity === 0"
      :variant="primary ? 'primary' : 'secondary'"
      :aria-label="`Adicionar ${item.name}`"
      @click="$emit('add')"
    >
      Adicionar
    </BaseButton>
    <div
      v-else
      class="item-buy__stepper"
      role="group"
      :aria-label="`Quantidade de ${item.name}`"
    >
      <BaseButton
        :aria-label="`Diminuir ${item.name}`"
        @click="$emit('change', quantity - 1)"
      >
        −
      </BaseButton>
      <output
        class="item-buy__quantity enc-number"
        :aria-label="`${quantity} no pedido`"
      >{{ quantity }}</output>
      <BaseButton
        :disabled="quantity >= maxQuantity"
        :aria-label="`Aumentar ${item.name}`"
        @click="$emit('change', quantity + 1)"
      >
        +
      </BaseButton>
    </div>
  </div>
</template>

<style scoped>
.item-buy__stepper {
  display: flex;
  align-items: center;
  gap: 8px;
}
.item-buy__stepper :deep(.enc-button) {
  min-width: var(--enc-control-height, 48px);
}
.item-buy__quantity {
  min-width: 32px;
  text-align: center;
}
</style>
