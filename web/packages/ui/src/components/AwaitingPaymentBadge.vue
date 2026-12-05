<script setup lang="ts">
/**
 * AwaitingPaymentBadge is "Aguardando pagamento" with its clock icon, in the
 * neutral colour: what a store page order shows in place of its status badge
 * while it waits for its payment at checkout (ADR 0046). It is a fixed word
 * read from the order's checkout, never a status of the store's list, so it
 * takes no label and no phase.
 */
import { IconClock } from '@tabler/icons-vue'
</script>

<template>
  <span
    class="enc-status-badge enc-status-badge--neutral"
    data-tone="neutral"
  >
    <IconClock
      :size="14"
      stroke-width="2"
      aria-hidden="true"
    />
    <span>Aguardando pagamento</span>
  </span>
</template>

<style scoped>
.enc-status-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  font-size: 12px;
  font-weight: 600;
  line-height: 16px;
  white-space: nowrap;
}
.enc-status-badge--neutral {
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
}
</style>
