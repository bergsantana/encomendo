<script setup lang="ts">
/**
 * KitDetail is one kit: its photos, name, description, items ("{qtd}× {peça}"),
 * "Trocar" on the items the owner allows swapping, the client options as
 * required choices, the price block and "Adicionar ao pedido". The price it
 * shows is the one the parent passes (the server's quote after a swap); it
 * adds nothing up itself. A swapped item shows the alternative's name. The
 * price block follows the owner's "Exibição de preços" (`display`); a kit on
 * request shows "Preço sob consulta" and "Consultar produto" and has no
 * "Adicionar ao pedido", "Trocar" or option choices: nothing there can be
 * ordered. With `shipping` it offers "Calcular frete" for the kit as chosen
 * (the server's options, ADR 0038).
 */
import type { CatalogDisplay, StoreKit, StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { formatMoney, safeUrl } from '../format'
import { missingOptions, type OptionPick } from '../options'
import { priceLines } from '../priceDisplay'
import type { ShippingView } from '../shipping'
import OptionChoices from './OptionChoices.vue'
import ProductPrice from './ProductPrice.vue'
import ShippingCalculator from './ShippingCalculator.vue'

const props = defineProps<{
  kit: StoreKit
  words: StoreWords
  /** swaps are the swaps chosen so far, by the kit item replaced and the item used instead. */
  swaps: { itemId: string; withItemId: string }[]
  picks: OptionPick[]
  /** price is the kit's price with the swaps, from the quote; left out, the kit's own price. */
  price?: { cents: number; currency: string }
  /** added is true right after "Adicionar ao pedido": "Kit adicionado ao pedido." with "Ver pedido". */
  added?: boolean
  /** display is "Exibição de preços"; left out, the price shows as it always did. */
  display?: CatalogDisplay
  /** shipping is "Calcular frete" for this kit; left out, the block is not drawn. */
  shipping?: ShippingView
}>()

const emit = defineEmits<{
  swap: [itemId: string]
  choose: [pick: OptionPick]
  add: []
  viewOrder: []
  shippingCep: [cep: string]
  calculateShipping: []
}>()

const attempted = ref(false)
// The kit's card line is for its listed price: a swap that changes the price drops it, never recomputes it.
const listedPrice = computed(() => props.price === undefined || props.price.cents === props.kit.price?.cents)
const product = computed(() => ({
  price: props.price ?? props.kit.price,
  priceOnRequest: props.kit.priceOnRequest,
  inquiryUrl: props.kit.inquiryUrl,
  cardInstallments: listedPrice.value ? props.kit.cardInstallments : undefined,
}))
const view = computed(() => priceLines(product.value, props.display))
const photos = computed(() => props.kit.photos.map((photo) => safeUrl(photo.url)).filter((url): url is string => url !== undefined))
// With a swap the sum of the singles is not the one the server sent.
const showSingles = computed(
  () => view.value.state === 'price' && props.swaps.length === 0 && props.kit.price !== undefined && props.kit.singleItemsTotal.cents !== props.kit.price.cents,
)

function shownName(itemId: string, name: string): string {
  const swap = props.swaps.find((candidate) => candidate.itemId === itemId)
  if (swap === undefined) return name
  const item = props.kit.items.find((candidate) => candidate.itemId === itemId)
  return item?.alternatives.find((alternative) => alternative.itemId === swap.withItemId)?.name ?? name
}

function add(): void {
  const incomplete = props.kit.items.some((item) => missingOptions(item.itemId, item.options, props.picks).length > 0)
  attempted.value = true
  if (!incomplete) emit('add')
}
</script>

<template>
  <article class="kit-detail">
    <img
      v-for="url in photos"
      :key="url"
      class="kit-detail__photo"
      :src="url"
      :alt="kit.name"
      width="960"
      height="720"
      loading="lazy"
      decoding="async"
    >
    <h2 class="kit-detail__name">
      {{ kit.name }}
    </h2>
    <p
      v-if="kit.description"
      class="kit-detail__description"
    >
      {{ kit.description }}
    </p>
    <ul class="kit-detail__items">
      <li
        v-for="item in kit.items"
        :key="item.itemId"
        class="kit-detail__item"
      >
        <div class="kit-detail__line">
          <span>{{ item.quantity }}× {{ shownName(item.itemId, item.name) }}</span>
          <BaseButton
            v-if="item.swappable && view.canBuy"
            :aria-label="`Trocar ${shownName(item.itemId, item.name)}`"
            @click="emit('swap', item.itemId)"
          >
            Trocar
          </BaseButton>
        </div>
        <OptionChoices
          v-if="item.options.length > 0 && view.canBuy"
          :item-id="item.itemId"
          :options="item.options"
          :picks="picks"
          :show-missing="attempted"
          @choose="emit('choose', $event)"
        />
      </li>
    </ul>
    <ProductPrice
      class="kit-detail__price"
      prefix="Kit:"
      :product="product"
      :name="kit.name"
      :display="display"
    />
    <p
      v-if="showSingles"
      class="kit-detail__singles"
    >
      Separados: <span class="enc-number">{{ formatMoney(kit.singleItemsTotal) }}</span>
    </p>
    <BaseButton
      v-if="view.canBuy"
      variant="primary"
      @click="add"
    >
      Adicionar ao pedido
    </BaseButton>
    <div
      v-if="added"
      class="kit-detail__added"
      role="status"
    >
      <p>Kit adicionado ao pedido.</p>
      <BaseButton @click="emit('viewOrder')">
        Ver pedido
      </BaseButton>
    </div>
    <ShippingCalculator
      v-if="shipping && !kit.priceOnRequest"
      :view="shipping"
      @update:cep="emit('shippingCep', $event)"
      @calculate="emit('calculateShipping')"
    />
  </article>
</template>

<style scoped>
.kit-detail {
  display: grid;
  gap: 12px;
  padding: 16px;
}
.kit-detail__photo {
  width: 100%;
  height: auto;
  aspect-ratio: 4 / 3;
  border-radius: var(--enc-radius-card);
  object-fit: cover;
}
.kit-detail__name {
  margin: 0;
  font-size: 22px;
  overflow-wrap: anywhere;
}
.kit-detail__description {
  margin: 0;
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.kit-detail__items {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.kit-detail__line {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  margin-bottom: 8px;
}
.kit-detail__price {
  margin: 0;
  font-size: 20px;
}
.kit-detail__singles {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.kit-detail__added {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 12px;
  border-radius: var(--enc-radius-card);
  border: 1px solid var(--enc-hairline);
  background: var(--enc-ground);
  color: var(--enc-ink);
  font-weight: 600;
}
.kit-detail__added p {
  margin: 0;
}
</style>
