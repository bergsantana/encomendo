<script setup lang="ts">
/**
 * LeadStatusBadge shows an Interessado's status as icon + word, never color
 * alone. It is not an order phase, so it does not use `StatusBadge`; it borrows
 * the same tokens by what each status means to the store:
 *
 * - Novo: waiting (orange), the store has the next move;
 * - Em conversa: planned (grey-blue), the store is talking to the person;
 * - Virou pedido: delivered (grey-green), final;
 * - Perdido: neutral.
 */
import type { LeadStatus } from '@encomendo/api'
import { IconBan, IconCircleCheck, IconClock, IconMessageCircle } from '@encomendo/ui'
import { computed } from 'vue'

import { statusWord } from '../labels'

const props = defineProps<{ status: LeadStatus }>()

const looks = {
  new: { tone: 'waiting', icon: IconClock },
  talking: { tone: 'planned', icon: IconMessageCircle },
  converted: { tone: 'delivered', icon: IconCircleCheck },
  lost: { tone: 'neutral', icon: IconBan },
} as const

const look = computed(() => looks[props.status])
</script>

<template>
  <span
    class="badge"
    :class="`badge--${look.tone}`"
    :data-status="status"
  >
    <component
      :is="look.icon"
      :size="14"
      stroke-width="2"
      aria-hidden="true"
    />
    <span>{{ statusWord[status] }}</span>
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
.badge--delivered { background: var(--enc-status-delivered-fill); color: var(--enc-status-delivered-text); }
.badge--neutral {
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
}
</style>
