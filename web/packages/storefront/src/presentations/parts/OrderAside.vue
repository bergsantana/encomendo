<script setup lang="ts">
/**
 * OrderAside is the order column of a wide styled home (ADR 0036): the
 * "Seu pedido" summary without "Remover" or "Continuar" (lines, total,
 * sinal, "Pronto até" and its hint, all from the server's quote) and a
 * primary "Ver pedido" link. With nothing in the cart it says "Seu pedido
 * está vazio.". It adds nothing up. Where it shows, the page hides the cart
 * bar, so the order is told once.
 */
import type { StoreSections } from '@encomendo/api'
import { IconArrowRight } from '@tabler/icons-vue'
import { useId } from 'vue'

import OrderSummary from '../../components/OrderSummary.vue'
import { plainClick, type HomeCart } from '../homeContract'

defineProps<{
  cart: HomeCart
  sections: StoreSections
  /** orderHref is the summary's route, so "Ver pedido" stays a real link. */
  orderHref: string
}>()

const emit = defineEmits<{ navigate: [target: 'order'] }>()

const emptyTitleId = useId()

function follow(event: MouseEvent): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('navigate', 'order')
}
</script>

<template>
  <aside
    class="order-aside"
    aria-label="Resumo do pedido"
  >
    <section
      v-if="cart.count === 0"
      class="order-aside__empty"
      :aria-labelledby="emptyTitleId"
    >
      <h2
        :id="emptyTitleId"
        class="order-aside__title"
      >
        Seu pedido
      </h2>
      <p>Seu pedido está vazio.</p>
    </section>
    <template v-else>
      <OrderSummary
        class="order-aside__summary"
        :quote="cart.quote"
        handover="pickup"
        :loading="cart.quoting || cart.quote === null"
        :editable="false"
        :sections="sections"
      />
      <a
        class="order-aside__open"
        :href="orderHref"
        @click="follow"
      >
        Ver pedido
        <IconArrowRight
          :size="20"
          aria-hidden="true"
        />
      </a>
    </template>
  </aside>
</template>

<style scoped>
.order-aside {
  display: grid;
  gap: 16px;
  padding: 20px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
.order-aside__empty > * {
  margin: 0;
}
.order-aside__empty {
  display: grid;
  gap: 12px;
}
.order-aside__title {
  font-size: 20px;
}
/* The aside is the card; the summary inside it drops its own frame. */
.order-aside .order-aside__summary {
  padding: 0;
  border: 0;
  background: none;
}
.order-aside__open {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: var(--enc-control-height, 48px);
  border-radius: var(--enc-radius-card);
  background: var(--enc-primary);
  color: var(--enc-primary-text, #fff);
  font-weight: 600;
  text-decoration: none;
}
.order-aside__open:hover {
  background: var(--enc-primary-hover);
}
</style>
