<script setup lang="ts">
/**
 * AwaitingPayment is the word "Aguardando pagamento" with its clock icon: what
 * a store page order shows in place of its steps and its date while it waits
 * for its payment at checkout (ADR 0046). It is a fixed word read from the
 * order's checkout, never a status of the store's list, and never colour alone.
 */
import { IconClock } from '@tabler/icons-vue'
</script>

<template>
  <span class="awaiting-payment">
    <IconClock
      :size="20"
      aria-hidden="true"
    />
    Aguardando pagamento
  </span>
</template>

<style scoped>
.awaiting-payment {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 700;
  color: var(--enc-status-neutral-text);
}
</style>
