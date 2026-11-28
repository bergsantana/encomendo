<script setup lang="ts">
/**
 * LowStockBadge is "Estoque baixo": icon and word in the alert colors, shown
 * next to an item whose available quantity fell below its minimum. The API
 * decides which items are low (`low`); this only draws it.
 */
import { IconAlertTriangle } from '@encomendo/ui'
</script>

<template>
  <span class="low-badge">
    <IconAlertTriangle
      :size="14"
      stroke-width="2"
      aria-hidden="true"
    />
    <span>Estoque baixo</span>
  </span>
</template>

<style scoped>
.low-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
  font-size: 12px;
  font-weight: 600;
  line-height: 16px;
  white-space: nowrap;
}
</style>
