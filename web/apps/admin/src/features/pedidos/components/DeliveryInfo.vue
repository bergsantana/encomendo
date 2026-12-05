<script setup lang="ts">
/**
 * DeliveryInfo is the promise the order screen leads with (admin v2):
 * "Entrega prevista" as its big date, how the order is handed over, and
 * "Precisa chegar até" as a separate fact, with "Alterar data" for the roles
 * that may change the promise; the screen leaves it out while the delay
 * banner offers the same change (`canChangeDate` is false). The dates are
 * the API's.
 */
import type { Order } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'

import { formatCivilDate } from '../../../format'

defineProps<{
  order: Order
  canChangeDate: boolean
}>()

const emit = defineEmits<{
  changeDate: []
}>()

function addressText(order: Order): string {
  const address = order.address
  if (address === null) return ''
  const place = [address.street, address.number].filter((part) => part !== '').join(', ')
  return [place, address.district, `${address.city}/${address.state}`].filter((part) => part !== '').join(' - ')
}
</script>

<template>
  <section
    class="delivery"
    aria-labelledby="delivery-title"
  >
    <h2
      id="delivery-title"
      class="title"
    >
      Entrega prevista
    </h2>
    <p class="date enc-number">
      {{ formatCivilDate(order.deliveryDate) }}
    </p>
    <p>{{ order.handover === 'pickup' ? 'Retirada na loja' : (order.address === null ? 'Entrega' : `Entrega em ${addressText(order)}`) }}</p>
    <p>Precisa chegar até <strong class="enc-number">{{ formatCivilDate(order.arrivalLimit) }}</strong></p>
    <BaseButton
      v-if="canChangeDate"
      class="change"
      variant="quiet"
      @click="emit('changeDate')"
    >
      Alterar data
    </BaseButton>
  </section>
</template>

<style scoped>
.delivery {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  min-width: 0;
}
p {
  margin: 0;
}
.title {
  margin: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  letter-spacing: -0.012em;
}
/* The promise is the figure the screen leads with (admin v2). */
.date {
  margin: 4px 0 5px;
  font-size: var(--enc-text-display, 36px);
  font-weight: 600;
  line-height: 1.12;
  letter-spacing: -0.03em;
}
.change {
  margin: 6px 0 0 -14px;
}
</style>
