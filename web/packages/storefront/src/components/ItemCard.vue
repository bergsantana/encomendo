<script setup lang="ts">
/**
 * ItemCard is one item of "Monte o seu": photo, name, price and the days it
 * takes, with "Adicionar" and, once it is in the cart, "−", the quantity and
 * "+" (1 to 99). "Pronta entrega" replaces the days when the server's quote
 * says the item is available for that quantity; it never shows a count.
 */
import type { StoreItem } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { formatDays, formatMoney, safeUrl } from '../format'

const props = defineProps<{
  item: StoreItem
  /** quantity is how many are in the cart; 0 shows "Adicionar". */
  quantity: number
  /** readyNow is the quote's "Pronta entrega" for this quantity. */
  readyNow?: boolean
}>()

defineEmits<{
  add: []
  /** change carries the new quantity; 0 removes the item from the cart. */
  change: [quantity: number]
}>()

const maxQuantity = 99
const photo = computed(() => safeUrl(props.item.photos[0]?.url))
</script>

<template>
  <article class="item-card">
    <img
      v-if="photo"
      class="item-card__photo"
      :src="photo"
      alt=""
    >
    <div class="item-card__body">
      <h3 class="item-card__name">
        {{ item.name }}
      </h3>
      <p class="item-card__price enc-number">
        {{ formatMoney(item.price) }}
      </p>
      <p class="item-card__meta">
        <template v-if="quantity > 0 && readyNow">
          Pronta entrega
        </template>
        <template v-else>
          Pronto em até {{ formatDays(item.readyDays) }}
        </template>
      </p>
      <BaseButton
        v-if="quantity === 0"
        variant="primary"
        :aria-label="`Adicionar ${item.name}`"
        @click="$emit('add')"
      >
        Adicionar
      </BaseButton>
      <div
        v-else
        class="item-card__stepper"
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
          class="item-card__quantity enc-number"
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
  </article>
</template>

<style scoped>
.item-card {
  display: grid;
  grid-template-columns: 96px 1fr;
  gap: 12px;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.item-card:not(:has(.item-card__photo)) {
  grid-template-columns: 1fr;
}
.item-card__photo {
  width: 96px;
  height: 96px;
  border-radius: var(--enc-radius-card);
  object-fit: cover;
}
.item-card__body {
  display: grid;
  gap: 4px;
  min-width: 0;
}
.item-card__name {
  margin: 0;
  font-size: 17px;
  overflow-wrap: anywhere;
}
.item-card__price,
.item-card__meta {
  margin: 0;
}
.item-card__meta {
  color: var(--enc-ink-secondary);
}
.item-card__stepper {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
}
.item-card__stepper :deep(.enc-button) {
  min-width: var(--enc-control-height, 48px);
}
.item-card__quantity {
  min-width: 32px;
  text-align: center;
}
</style>
