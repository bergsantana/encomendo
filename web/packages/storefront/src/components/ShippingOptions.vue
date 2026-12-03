<script setup lang="ts">
/**
 * ShippingOptions is the list of ways to ship a cart to a CEP: each option
 * with its name ("Correios SEDEX", or the store's own rule), its price ("Grátis"
 * when free) and "Chega em até {n} dias úteis depois de enviado". With
 * `selectable` it is a radio group for the checkout and the cart; without,
 * a plain list for a detail page. The prices and days are the server's; the
 * list never adds or sorts (the API sends it cheapest first). "Retirar na
 * loja" is not here: it is the order's other way to receive, its own choice.
 */
import type { StoreShippingOption } from '@encomendo/api'
import { useId } from 'vue'

import { formatMoney } from '../format'
import { daysLine } from '../shipping'

withDefaults(
  defineProps<{
    options: StoreShippingOption[]
    /** chosenId is the picked option, null when none. */
    chosenId?: string | null
    selectable?: boolean
  }>(),
  { chosenId: null, selectable: false },
)

defineEmits<{ choose: [optionId: string] }>()

const group = useId()
const legend = useId()
</script>

<template>
  <div class="ship-options">
    <div
      v-if="selectable"
      role="radiogroup"
      class="ship-options__list"
      :aria-labelledby="legend"
    >
      <span
        :id="legend"
        class="ship-options__legend"
      >Opções de frete</span>
      <label
        v-for="option in options"
        :key="option.id"
        class="enc-check ship-options__option"
        :class="{ 'ship-options__option--chosen': option.id === chosenId }"
      >
        <input
          type="radio"
          :name="group"
          :value="option.id"
          :checked="option.id === chosenId"
          @change="$emit('choose', option.id)"
        >
        <span class="ship-options__text">
          <span class="ship-options__head">
            <span class="ship-options__name">{{ option.name }}</span>
            <span class="enc-number">{{ option.free ? 'Grátis' : formatMoney(option.price) }}</span>
          </span>
          <span class="ship-options__days">{{ daysLine(option.days) }}</span>
        </span>
      </label>
    </div>
    <ul
      v-else
      class="ship-options__list"
    >
      <li
        v-for="option in options"
        :key="option.id"
        class="ship-options__option"
      >
        <span class="ship-options__text">
          <span class="ship-options__head">
            <span class="ship-options__name">{{ option.name }}</span>
            <span class="enc-number">{{ option.free ? 'Grátis' : formatMoney(option.price) }}</span>
          </span>
          <span class="ship-options__days">{{ daysLine(option.days) }}</span>
        </span>
      </li>
    </ul>
    <p class="ship-options__note">
      O prazo da transportadora começa quando o pedido sai da loja.
    </p>
  </div>
</template>

<style scoped>
.ship-options {
  display: grid;
  gap: 8px;
  min-width: 0;
}
.ship-options__list {
  display: grid;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.ship-options__legend {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
.ship-options__option {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  box-sizing: border-box;
  min-width: 0;
  padding: 10px 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.ship-options__option--chosen {
  border-color: var(--enc-ink);
  box-shadow: inset 0 0 0 1px var(--enc-ink);
}
.ship-options__option input {
  flex: none;
  width: 24px;
  height: 24px;
  margin: 0;
}
.ship-options__text {
  display: grid;
  gap: 2px;
  flex: 1;
  min-width: 0;
}
.ship-options__head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 4px 12px;
  font-weight: 600;
}
.ship-options__name {
  overflow-wrap: anywhere;
}
.ship-options__days,
.ship-options__note {
  margin: 0;
  color: var(--enc-ink-secondary);
}
</style>
