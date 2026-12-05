<script setup lang="ts">
/**
 * OrderHeader is "Pedido P-0231": the screen's title with the number in the
 * code face and the status badge beside it (the words of the order's own
 * workflow, the color of its phase; "Aguardando pagamento" in its place while
 * a store page order waits for its payment at checkout, ADR 0046), and under
 * it the customer's name and "Criado em {data}". The customer's contact and
 * document are CustomerPanel's (admin v2). Its `actions` slot holds the
 * order's "Mais ações" menu.
 */
import type { Order } from '@encomendo/api'
import { AwaitingPaymentBadge, PageHeader, StatusBadge } from '@encomendo/ui'

import { formatDate } from '../../../format'

defineProps<{
  order: Order
  /** timeZone is the store's, so "Criado em" shows the day the store lived it. */
  timeZone?: string
}>()
</script>

<template>
  <div class="header">
    <PageHeader :title="`Pedido ${order.number}`">
      <template #title>
        Pedido <span class="enc-code">{{ order.number }}</span>
      </template>
      <template #status>
        <AwaitingPaymentBadge v-if="order.checkout?.state === 'awaiting'" />
        <StatusBadge
          v-else
          :label="order.status.label"
          :phase="order.status.phase"
        />
      </template>
      <p class="context">
        {{ order.customer.name }} · Criado em {{ formatDate(order.createdAt, timeZone) }}
      </p>
      <template
        v-if="$slots.actions"
        #actions
      >
        <slot name="actions" />
      </template>
    </PageHeader>
  </div>
</template>

<style scoped>
.header {
  width: 100%;
}
.context {
  margin: 0;
  overflow-wrap: anywhere;
}
</style>
