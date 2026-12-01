<script setup lang="ts">
/**
 * OrderHeader is "Pedido P-0231": the screen's title with the number in the
 * code face, the status badge (the words of the order's own workflow, the
 * color of its phase), the customer with the WhatsApp number and "Abrir
 * conversa no WhatsApp", and "Criado em {data}". Its `actions` slot holds the
 * order's "Mais ações" menu.
 */
import type { Order } from '@encomendo/api'
import { BaseButton, PageHeader, StatusBadge } from '@encomendo/ui'

import { formatDate } from '../../../format'
import { formatWhatsapp } from '../../../phone'

defineProps<{
  order: Order
  /** timeZone is the store's, so "Criado em" shows the day the store lived it. */
  timeZone?: string
}>()

const emit = defineEmits<{
  /** chat asks to open the customer's chat, with the link the API sent. */
  chat: []
}>()
</script>

<template>
  <div class="header">
    <PageHeader :title="`Pedido ${order.number}`">
      <template #title>
        Pedido <span class="enc-code">{{ order.number }}</span>
      </template>
      <div class="context">
        <StatusBadge
          class="badge"
          :label="order.status.label"
          :phase="order.status.phase"
        />
        <p class="customer">
          <strong>{{ order.customer.name }}</strong>
          <span>{{ formatWhatsapp(order.customer.phone) }}</span>
          <BaseButton @click="emit('chat')">
            Abrir conversa no WhatsApp
          </BaseButton>
        </p>
        <p>Criado em {{ formatDate(order.createdAt, timeZone) }}</p>
      </div>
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
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
.customer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
.customer strong {
  color: var(--enc-ink);
}

/* Phone: the customer's button takes the row, as every phone button does. */
@media (max-width: 640px) {
  .customer {
    align-self: stretch;
  }
  .customer button {
    flex: 1 1 100%;
  }
}
</style>
