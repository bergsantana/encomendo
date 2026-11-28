<script setup lang="ts">
/**
 * StoreOrderBlock sits under the customer on the order screen. For an order
 * made on the store page it says when, as whom (when the client typed a name
 * other than the customer's), the client's e-mail and "Observação do
 * cliente". For an order a client account holds it says "Na conta do
 * cliente", and the Dono and Admin may "Desvincular da conta do cliente". It
 * shows nothing for an order the team made that no account holds. Everything
 * the client typed is plain text.
 */
import type { Order } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { useId } from 'vue'

import { formatDate } from '../../../format'

defineProps<{
  order: Order
  timeZone?: string
  /** canUnlink is `order:manage`; the API checks it again. */
  canUnlink: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  unlink: []
}>()

const titleId = useId()
</script>

<template>
  <section
    v-if="order.origin === 'store' || order.clientLinked"
    class="store-block"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="enc-visually-hidden"
    >
      Pedido da loja
    </h2>
    <template v-if="order.origin === 'store'">
      <p>Feito pela página da loja em {{ formatDate(order.createdAt, timeZone) }}</p>
      <p v-if="order.contact?.differsFromCustomer">
        Pedido feito como {{ order.contact.name }}
      </p>
      <p v-if="order.contact?.email">
        E-mail do cliente: {{ order.contact.email }}
      </p>
      <p v-if="order.contact?.note">
        <strong>Observação do cliente</strong>
        <span class="note">{{ order.contact.note }}</span>
      </p>
    </template>
    <div
      v-if="order.clientLinked"
      class="linked"
    >
      <p><strong>Na conta do cliente</strong></p>
      <BaseButton
        v-if="canUnlink"
        :disabled="busy"
        @click="emit('unlink')"
      >
        Desvincular da conta do cliente
      </BaseButton>
    </div>
  </section>
</template>

<style scoped>
.store-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: flex-start;
  width: 100%;
}
p {
  margin: 0;
}
.note {
  display: block;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.linked {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}

@media (max-width: 640px) {
  .linked {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
