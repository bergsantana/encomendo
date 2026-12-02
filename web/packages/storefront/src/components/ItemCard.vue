<script setup lang="ts">
/**
 * ItemCard is one item of "Monte o seu": photo, name, price and the days it
 * takes, with "Adicionar" and, once it is in the cart, "−", the quantity and
 * "+" (1 to 99). "Pronta entrega" replaces the days when the server's quote
 * says the item is available for that quantity; it never shows a count.
 * `variant` only arranges it: 'list' (the default) puts a small photo beside
 * the text; 'tile' puts a wide photo on top, and beside the text again on a
 * phone-wide `store` container. 'row' (Esportiva) is that tile with a compact
 * phone form: a 72 px photo, or none, so a long list stays short. With no
 * photo the photo area is left out.
 */
import type { StoreItem } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { formatDays, formatMoney, safeUrl } from '../format'

const props = withDefaults(
  defineProps<{
    item: StoreItem
    /** quantity is how many are in the cart; 0 shows "Adicionar". */
    quantity: number
    /** readyNow is the quote's "Pronta entrega" for this quantity. */
    readyNow?: boolean
    variant?: 'list' | 'tile' | 'row'
  }>(),
  { readyNow: false, variant: 'list' },
)

defineEmits<{
  add: []
  /** change carries the new quantity; 0 removes the item from the cart. */
  change: [quantity: number]
}>()

const maxQuantity = 99
const photo = computed(() => safeUrl(props.item.photos[0]?.url))
</script>

<template>
  <article
    class="item-card"
    :class="`item-card--${variant}`"
  >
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
:is(.item-card--tile, .item-card--row) {
  box-sizing: border-box;
  height: 100%;
  grid-template-columns: 1fr;
  grid-template-rows: auto 1fr;
  gap: 0;
  padding: 0;
  overflow: hidden;
}
:is(.item-card--tile, .item-card--row) .item-card__photo {
  width: 100%;
  height: auto;
  aspect-ratio: 16 / 9;
  border-radius: 0;
}
:is(.item-card--tile, .item-card--row) .item-card__body {
  align-content: start;
  padding: 12px 16px 16px;
}
:is(.item-card--tile, .item-card--row) .item-card__price {
  font-size: 20px;
  font-weight: 600;
}
:is(.item-card--tile, .item-card--row) .item-card__body > :deep(.enc-button),
:is(.item-card--tile, .item-card--row) .item-card__stepper {
  margin-top: 8px;
}
/* On a phone a tile reads as a row: the photo beside the text keeps the list short. */
@container store (max-width: 640px) {
  .item-card--tile {
    grid-template-columns: 112px 1fr;
    grid-template-rows: auto;
    gap: 12px;
    padding: 12px;
  }
  .item-card--tile:not(:has(.item-card__photo)) {
    grid-template-columns: 1fr;
  }
  .item-card--tile .item-card__photo {
    width: 112px;
    height: 112px;
    aspect-ratio: auto;
    border-radius: var(--enc-radius-card);
  }
  .item-card--tile .item-card__body {
    padding: 0;
  }
}
/* At 320 px the text keeps the room it needs; the photo gives way. */
@container store (max-width: 360px) {
  .item-card--tile {
    grid-template-columns: 80px 1fr;
  }
  .item-card--tile .item-card__photo {
    width: 80px;
    height: 80px;
  }
}
/* Esportiva's row: on a phone the photo shrinks to a thumbnail and the controls stay in reach. */
@container store (max-width: 640px) {
  .item-card--row {
    grid-template-columns: 72px 1fr;
    grid-template-rows: auto;
    gap: 12px;
    padding: 12px;
  }
  .item-card--row:not(:has(.item-card__photo)) {
    grid-template-columns: 1fr;
  }
  .item-card--row .item-card__photo {
    width: 72px;
    height: 72px;
    aspect-ratio: auto;
    border-radius: var(--enc-radius-card);
  }
  .item-card--row .item-card__body {
    padding: 0;
  }
  .item-card--row .item-card__price {
    font-size: 18px;
  }
}
</style>
