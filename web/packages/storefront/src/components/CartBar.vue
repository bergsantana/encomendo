<script setup lang="ts">
/**
 * CartBar is the bar fixed at the bottom while the cart has something:
 * "{n} {peças} · R$ {total}" and "Ver pedido". The total is the server's
 * quote; the bar never adds prices up.
 */
import type { StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'

import { countWords, formatMoney, type MoneyValue } from '../format'

defineProps<{
  /** count is how many items are in the cart. */
  count: number
  total: MoneyValue
  words: StoreWords
}>()

defineEmits<{ open: [] }>()
</script>

<template>
  <aside
    v-if="count > 0"
    class="cart-bar"
    aria-label="Resumo do pedido"
  >
    <p class="cart-bar__text enc-number">
      {{ countWords(count, words) }} · {{ formatMoney(total) }}
    </p>
    <BaseButton
      variant="primary"
      @click="$emit('open')"
    >
      Ver pedido
    </BaseButton>
  </aside>
</template>

<style scoped>
.cart-bar {
  position: fixed;
  inset: auto 0 0;
  z-index: 5;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border-top: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
}
.cart-bar__text {
  margin: 0;
}
</style>
