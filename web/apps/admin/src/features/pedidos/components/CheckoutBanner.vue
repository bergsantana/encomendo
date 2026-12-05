<script setup lang="ts">
/**
 * CheckoutBanner says where a store page order placed under "Pagar ao fazer o
 * pedido" stands while it waits for its payment, or after the system cancelled
 * it unpaid (ADR 0046). Awaiting: "Aguardando pagamento do cliente…" with the
 * deadline in the store's time zone, and the owner's "Liberar sem o
 * pagamento". Expired: "Cancelado pelo sistema: não foi pago em 24 horas." and
 * what became of a payment that came after the cancel. The state, the dates
 * and the late payment are the API's; this only words them.
 */
import type { OrderCheckout } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { formatDeadline } from '../../../format'

const props = defineProps<{
  checkout: OrderCheckout
  /** timeZone is the store's, so the deadline shows the hour the store lives. */
  timeZone?: string
  /** canRelease is `order:override` (the owner): "Liberar sem o pagamento". */
  canRelease: boolean
  busy: boolean
}>()

const emit = defineEmits<{ release: [] }>()

const until = computed(() => formatDeadline(props.checkout.expiresAt, props.timeZone))

/** lateWords is the order's refund of a payment that came after the cancel; "A devolver" is the one the owner finishes. */
const lateWords = computed(() => {
  switch (props.checkout.latePayment) {
    case 'refunding':
      return 'Pagamento feito depois do cancelamento: devolvendo pelo Asaas'
    case 'refunded':
      return 'Pagamento devolvido pelo sistema'
    case 'to_refund':
      return 'A devolver: o pagamento veio depois do cancelamento e a devolução automática falhou. Devolva pelo Asaas.'
    default:
      return null
  }
})
</script>

<template>
  <section
    v-if="checkout.state === 'awaiting'"
    class="checkout checkout--awaiting"
    aria-label="Aguardando pagamento"
  >
    <p>Aguardando pagamento do cliente. O pedido entra na fila quando for pago, e é cancelado sozinho em {{ until }}.</p>
    <BaseButton
      v-if="canRelease"
      :disabled="busy"
      @click="emit('release')"
    >
      Liberar sem o pagamento
    </BaseButton>
  </section>
  <section
    v-else-if="checkout.state === 'expired'"
    class="checkout"
    aria-label="Pedido cancelado por falta de pagamento"
  >
    <p>Cancelado pelo sistema: não foi pago em 24 horas.</p>
    <p
      v-if="lateWords"
      class="late"
    >
      {{ lateWords }}
    </p>
  </section>
</template>

<style scoped>
.checkout {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-neutral-fill);
  color: var(--enc-ink);
  font-weight: 600;
}
.checkout p {
  margin: 0;
}
.late {
  flex-basis: 100%;
}
@media (max-width: 640px) {
  .checkout > .enc-button {
    width: 100%;
  }
}
</style>
