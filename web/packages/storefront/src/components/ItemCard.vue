<script setup lang="ts">
/**
 * ItemCard is one item of "Monte o seu": photo, name, price and the days it
 * takes, with "Adicionar" and, once it is in the cart, "−", the quantity and
 * "+" (1 to 99). "Pronta entrega" replaces the days when the server's quote
 * says the item is available for that quantity; it never shows a count.
 * The name is a button that emits `open` (the item's detail, ItemDetail); a
 * transparent layer from it covers the whole card, so the photo opens it too,
 * while the price link and the controls stay above it and keep their own
 * click. The controls are ItemBuyControls.
 * `variant` only arranges it: 'list' (the default) puts a small photo beside
 * the text; 'tile' puts a wide photo on top, and beside the text again on a
 * phone-wide `store` container. 'row' (Esportiva) is that tile with a compact
 * phone form: a 72 px photo, or none, so a long list stays short. With no
 * photo the photo area is left out. The price follows the owner's
 * "Exibição de preços" (`display`); an item on request or without a price
 * has no "Adicionar" and no stepper, so it never reaches the cart. The photo
 * is a thumbnail of the first one, lazy and sized to avoid layout shift.
 */
import type { CatalogDisplay, StoreItem } from '@encomendo/api'
import { computed } from 'vue'

import { formatDays, safeUrl } from '../format'
import ItemBuyControls from './ItemBuyControls.vue'
import ProductPrice from './ProductPrice.vue'

const props = withDefaults(
  defineProps<{
    item: StoreItem
    /** quantity is how many are in the cart; 0 shows "Adicionar". */
    quantity: number
    /** readyNow is the quote's "Pronta entrega" for this quantity. */
    readyNow?: boolean
    variant?: 'list' | 'tile' | 'row'
    /** display is "Exibição de preços"; left out, the price shows as it always did. */
    display?: CatalogDisplay
  }>(),
  { readyNow: false, variant: 'list', display: undefined },
)

const emit = defineEmits<{
  add: []
  /** change carries the new quantity; 0 removes the item from the cart. */
  change: [quantity: number]
  /** open asks for the item's detail; the page shows it outside the catalog's size container. */
  open: []
}>()

const photo = computed(() => safeUrl(props.item.photos[0]?.url))

function open(event: MouseEvent): void {
  // Safari does not focus a button on click; focus it, so the detail hands focus back here when it closes.
  if (event.currentTarget instanceof HTMLElement) event.currentTarget.focus()
  emit('open')
}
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
      width="96"
      height="96"
      loading="lazy"
      decoding="async"
    >
    <div class="item-card__body">
      <h3 class="item-card__name">
        <button
          type="button"
          class="item-card__open"
          aria-haspopup="dialog"
          @click="open"
        >
          {{ item.name }}
        </button>
      </h3>
      <ProductPrice
        class="item-card__price"
        :product="item"
        :name="item.name"
        :display="display"
      />
      <p class="item-card__meta">
        <template v-if="quantity > 0 && readyNow">
          Pronta entrega
        </template>
        <template v-else>
          Pronto em até {{ formatDays(item.readyDays) }}
        </template>
      </p>
      <ItemBuyControls
        class="item-card__buy"
        :item="item"
        :quantity="quantity"
        :display="display"
        @add="emit('add')"
        @change="emit('change', $event)"
      />
    </div>
  </article>
</template>

<style scoped>
.item-card {
  position: relative;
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
/* The name is the one tab stop that opens the detail; its layer covers the card, so the photo is a target too. */
.item-card__open {
  padding: 0;
  border: 0;
  background: none;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.item-card__open:hover {
  text-decoration: underline;
}
.item-card__open::after {
  content: '';
  position: absolute;
  inset: 0;
}
/* The focus ring goes around the whole card, where the click target is. */
.item-card__open:focus-visible {
  outline: none;
}
.item-card__open:focus-visible::after {
  outline: 2px solid var(--enc-accent);
  outline-offset: -2px;
  border-radius: var(--enc-radius-card);
}
/* The price link and the controls sit above the layer and keep their own click. */
.item-card__buy,
.item-card__price :deep(a) {
  position: relative;
  z-index: 1;
}
.item-card__price,
.item-card__meta {
  margin: 0;
}
.item-card__meta {
  color: var(--enc-ink-secondary);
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
:is(.item-card--tile, .item-card--row) .item-card__buy {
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
