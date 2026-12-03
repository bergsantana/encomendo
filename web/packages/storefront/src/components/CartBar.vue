<script setup lang="ts">
/**
 * CartBar is the bar fixed at the bottom while the cart has something:
 * "{n} {peças} · R$ {total}" and "Ver pedido". The total and the date are the
 * server's quote; the bar never adds prices up. With a ready date it also
 * says "Pronto até {data}" and "Se o sinal for pago hoje." (every page style,
 * Padrão included; docs/product/design-document.md, store page cart bar).
 */
import type { StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'

import { countWords, formatMoney, formatWeekdayDate, type MoneyValue } from '../format'

defineProps<{
  /** count is how many items are in the cart. */
  count: number
  total: MoneyValue
  words: StoreWords
  /** readyBy is the quote's "Pronto até" day; without one (no quote yet) the bar shows no date. */
  readyBy?: string
  /** updating says the quote is being recalculated: the last total and date stay, with a status. */
  updating?: boolean
  /** noDepositDue is the quote's flag: no sinal is awaited, so the date counts from the order, not from the sinal. */
  noDepositDue?: boolean
}>()

defineEmits<{ open: [] }>()
</script>

<template>
  <aside
    v-if="count > 0"
    class="cart-bar"
    aria-label="Resumo do pedido"
  >
    <div class="cart-bar__text">
      <p class="cart-bar__total enc-number">
        {{ countWords(count, words) }} · {{ formatMoney(total) }}
      </p>
      <template v-if="readyBy">
        <p class="cart-bar__ready">
          Pronto até {{ formatWeekdayDate(readyBy) }}
        </p>
        <p
          v-if="updating"
          class="cart-bar__hint"
          role="status"
        >
          Atualizando o total…
        </p>
        <p
          v-else
          class="cart-bar__hint"
        >
          {{ noDepositDue ? 'Se o pedido for feito hoje.' : 'Se o sinal for pago hoje.' }}
        </p>
      </template>
      <p
        v-else-if="updating"
        class="cart-bar__hint"
        role="status"
      >
        Atualizando o total…
      </p>
    </div>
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
  min-width: 0;
}
.cart-bar__text > p {
  margin: 0;
}
.cart-bar__ready {
  font-weight: 600;
  font-size: 14px;
}
.cart-bar__hint {
  color: var(--enc-ink-secondary);
  font-size: 13px;
}
.cart-bar > :last-child {
  flex-shrink: 0;
}
</style>
