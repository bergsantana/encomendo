<script setup lang="ts">
/**
 * ItemDetail is one catalog item opened from its card: all its photos (the
 * main one and thumbnails), name, description, price, "Pronto em até {n}
 * dias" and the same "Adicionar" or stepper the card offers. It is a
 * BaseDialog, so it traps focus, closes on Escape and hands focus back to
 * the card that opened it; on a phone BaseDialog makes it a full-height
 * sheet, and "Fechar" is always on screen. The price follows the owner's
 * "Exibição de preços" (`display`): an item on request shows "Preço sob
 * consulta" and "Consultar produto" and has no "Adicionar", never "R$ 0,00".
 * The description is plain text that keeps the owner's line breaks; it is
 * never rendered as HTML. "Adicionar" only emits `add`: the page opens the
 * options sheet for an item that has options, as it does from the card.
 * With `shipping` the dialog offers "Calcular frete" for one of the item (the
 * server's options, ADR 0038); an item on request has none. Mount it outside
 * the `store` size container, as every sheet (StoreHome).
 */
import type { CatalogDisplay, StoreItem } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { formatDays, safeUrl } from '../format'
import type { ShippingView } from '../shipping'
import ItemBuyControls from './ItemBuyControls.vue'
import ProductPrice from './ProductPrice.vue'
import ShippingCalculator from './ShippingCalculator.vue'

const props = withDefaults(
  defineProps<{
    item: StoreItem
    /** quantity is how many are in the cart; 0 shows "Adicionar". */
    quantity: number
    /** readyNow is the quote's "Pronta entrega" for this quantity. */
    readyNow?: boolean
    /** display is "Exibição de preços"; left out, the price shows as it always did. */
    display?: CatalogDisplay
    /** shipping is "Calcular frete" for this item; left out, the block is not drawn. */
    shipping?: ShippingView
  }>(),
  { readyNow: false, display: undefined, shipping: undefined },
)

const emit = defineEmits<{
  add: []
  /** change carries the new quantity; 0 removes the item from the cart. */
  change: [quantity: number]
  close: []
  shippingCep: [cep: string]
  calculateShipping: []
}>()

const photos = computed(() => props.item.photos.map((photo) => safeUrl(photo.url)).filter((url): url is string => url !== undefined))
const current = ref(0)
const shown = computed(() => photos.value[current.value] ?? photos.value[0])
const choices = computed(() => props.item.options.map((option) => option.name).join(', '))
</script>

<template>
  <BaseDialog
    :title="item.name"
    @close="emit('close')"
  >
    <div class="item-detail__content">
      <figure
        v-if="shown"
        class="item-detail__gallery"
      >
        <img
          class="item-detail__photo"
          :src="shown"
          :alt="item.name"
          width="960"
          height="720"
          loading="lazy"
          decoding="async"
        >
        <ul
          v-if="photos.length > 1"
          class="item-detail__thumbs"
          aria-label="Fotos"
        >
          <li
            v-for="(url, index) in photos"
            :key="url"
          >
            <button
              type="button"
              class="item-detail__thumb"
              :aria-label="`Ver foto ${index + 1} de ${photos.length}`"
              :aria-current="index === current ? 'true' : undefined"
              @click="current = index"
            >
              <img
                :src="url"
                alt=""
                width="64"
                height="64"
                loading="lazy"
                decoding="async"
              >
            </button>
          </li>
        </ul>
      </figure>
      <ProductPrice
        class="item-detail__price"
        :product="item"
        :name="item.name"
        :display="display"
      />
      <p class="item-detail__meta">
        <template v-if="quantity > 0 && readyNow">
          Pronta entrega
        </template>
        <template v-else>
          Pronto em até {{ formatDays(item.readyDays) }}
        </template>
      </p>
      <p
        v-if="item.description"
        class="item-detail__description"
      >
        {{ item.description }}
      </p>
      <p
        v-if="choices !== ''"
        class="item-detail__meta"
      >
        Você escolhe: {{ choices }}.
      </p>
      <ShippingCalculator
        v-if="shipping && !item.priceOnRequest"
        :view="shipping"
        @update:cep="emit('shippingCep', $event)"
        @calculate="emit('calculateShipping')"
      />
    </div>
    <div class="item-detail__actions enc-sheet-actions">
      <ItemBuyControls
        :item="item"
        :quantity="quantity"
        :display="display"
        primary
        @add="emit('add')"
        @change="emit('change', $event)"
      />
      <BaseButton @click="emit('close')">
        Fechar
      </BaseButton>
    </div>
  </BaseDialog>
</template>

<style scoped>
.item-detail__content {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.item-detail__gallery {
  display: grid;
  gap: 8px;
  margin: 0;
}
.item-detail__photo {
  display: block;
  width: 100%;
  height: auto;
  aspect-ratio: 4 / 3;
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
  object-fit: cover;
}
.item-detail__thumbs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.item-detail__thumb {
  display: block;
  box-sizing: border-box;
  width: 64px;
  height: 64px;
  padding: 0;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  overflow: hidden;
  cursor: pointer;
}
.item-detail__thumb[aria-current='true'] {
  border-color: var(--enc-ink);
  box-shadow: inset 0 0 0 2px var(--enc-accent);
}
.item-detail__thumb img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.item-detail__description {
  margin: 0;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.item-detail__price {
  font-size: 20px;
  font-weight: 600;
}
.item-detail__meta {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.item-detail__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 16px;
}
/* Beside a phone's sticky footer (tokens.css), the dialog keeps its buttons on screen while a long description scrolls. */
@media (min-width: 641px) {
  .item-detail__photo {
    max-height: min(360px, 40vh);
  }
  .item-detail__actions {
    position: sticky;
    bottom: -24px;
    z-index: 1;
    justify-content: space-between;
    margin: 16px -24px -24px;
    padding: 12px 24px;
    border-top: 1px solid var(--enc-hairline);
    background: var(--enc-surface);
  }
}
</style>
