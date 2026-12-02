<script setup lang="ts">
/**
 * DeliveryInfo is "Entrega": the promised date ("Entrega prevista"), "Precisa
 * chegar até", and how the order is handed over, with "Alterar data" for the
 * roles that may change the promise; the screen leaves it out while the delay
 * banner offers the same change (`canChangeDate` is false). Its slot holds the order's timeline, so
 * the dates and the picture of them are one block. The dates are the API's.
 */
import type { Order } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'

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
  <PageSection
    class="delivery"
    title="Entrega"
    aria-label="Entrega"
  >
    <template
      v-if="canChangeDate"
      #actions
    >
      <BaseButton
        variant="quiet"
        @click="emit('changeDate')"
      >
        Alterar data
      </BaseButton>
    </template>
    <div class="dates">
      <p>Entrega prevista: <strong class="enc-number">{{ formatCivilDate(order.deliveryDate) }}</strong></p>
      <p>Precisa chegar até: <strong class="enc-number">{{ formatCivilDate(order.arrivalLimit) }}</strong></p>
      <p>{{ order.handover === 'pickup' ? 'Retirada na loja' : (order.address === null ? 'Entrega' : `Entrega em ${addressText(order)}`) }}</p>
    </div>
    <slot />
  </PageSection>
</template>

<style scoped>
.dates {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-1) var(--enc-space-5);
}
p {
  margin: 0;
}

@media (max-width: 640px) {
  .dates {
    flex-direction: column;
  }
}
</style>
