<script setup lang="ts">
/**
 * CheckoutOutcome is the line under "Pagamentos" that says how an order
 * placed under "Pagar ao fazer o pedido" left its wait (ADR 0046): "Pago ao
 * fazer o pedido", or "Liberado sem o pagamento por {nome}". `releasedBy` is
 * the member the history names; without it the line has no name.
 */
import type { OrderCheckout } from '@encomendo/api'

defineProps<{
  checkout: OrderCheckout
  releasedBy?: string
}>()
</script>

<template>
  <p
    v-if="checkout.state === 'paid'"
    class="outcome"
  >
    Pago ao fazer o pedido
  </p>
  <p
    v-else-if="checkout.state === 'released'"
    class="outcome"
  >
    Liberado sem o pagamento{{ releasedBy ? ` por ${releasedBy}` : '' }}
  </p>
</template>

<style scoped>
.outcome {
  margin: 0;
  font-weight: 600;
}
</style>
