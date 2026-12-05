<script setup lang="ts">
/**
 * ToneBadge is a status as icon + word on one of the status tones, never color
 * alone. Template and campaign statuses are not order phases, so they do not
 * use `StatusBadge`; they borrow the same tokens by what each status means to
 * the store (the wrappers `TemplateStatusBadge` and `CampaignStatusBadge`
 * choose the tone and icon).
 */
import type { Component } from 'vue'

defineProps<{
  tone: 'planned' | 'waiting' | 'ready' | 'alert' | 'delivered' | 'neutral'
  icon: Component
  word: string
  status: string
}>()
</script>

<template>
  <span
    class="badge"
    :class="`badge--${tone}`"
    :data-status="status"
  >
    <component
      :is="icon"
      :size="14"
      stroke-width="2"
      aria-hidden="true"
    />
    <span>{{ word }}</span>
  </span>
</template>

<style scoped>
.badge {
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
.badge--planned { background: var(--enc-status-planned-fill); color: var(--enc-status-planned-text); }
.badge--waiting { background: var(--enc-status-waiting-fill); color: var(--enc-status-waiting-text); }
.badge--ready { background: var(--enc-status-ready-fill); color: var(--enc-status-ready-text); }
.badge--alert { background: var(--enc-status-alert-fill); color: var(--enc-status-alert-text); }
.badge--delivered { background: var(--enc-status-delivered-fill); color: var(--enc-status-delivered-text); }
.badge--neutral {
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
}
</style>
