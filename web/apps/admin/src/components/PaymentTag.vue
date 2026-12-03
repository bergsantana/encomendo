<script setup lang="ts">
/**
 * PaymentTag is the state of an online payment thing, as icon and word: the
 * Asaas account ("Aprovada") or a Cobrança ("Paga", "A devolver"). Colour only
 * repeats what the word says, so it is never the only sign (web/CLAUDE.md,
 * status). It uses the status tokens and invents no colour; the screen picks
 * the tone, the API's state decides the word.
 */
import type { Component } from 'vue'

defineProps<{
  label: string
  icon: Component
  /** tone is the status token family: `ready` (done), `waiting`, `alert`, `planned` or `neutral`. */
  tone: 'ready' | 'waiting' | 'alert' | 'planned' | 'neutral'
}>()
</script>

<template>
  <span
    class="payment-tag"
    :data-tone="tone"
  >
    <component
      :is="icon"
      :size="14"
      stroke-width="2"
      aria-hidden="true"
    />
    <span>{{ label }}</span>
  </span>
</template>

<style scoped>
.payment-tag {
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
[data-tone='ready'] {
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
}
[data-tone='waiting'] {
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
}
[data-tone='alert'] {
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
}
[data-tone='planned'] {
  background: var(--enc-status-planned-fill);
  color: var(--enc-status-planned-text);
}
[data-tone='neutral'] {
  background: var(--enc-status-neutral-fill);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
  color: var(--enc-status-neutral-text);
}
</style>
