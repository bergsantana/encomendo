<script setup lang="ts">
/**
 * AdStatusBadge shows an ad's status as icon + word, never color alone. An
 * ad's status is not an order phase, so it does not use `StatusBadge`; it
 * borrows the same tokens, by what each status means to the store:
 *
 * - Rascunho: neutral (nothing has happened at Meta yet);
 * - Em análise: waiting (orange), Meta has the next move;
 * - Ativo: ready (green), the ad is running;
 * - Pausado: planned (grey-blue), stopped by the store, can be resumed;
 * - Encerrado: delivered (grey-green), finished for good;
 * - Recusado: alert (red), Meta said no and the store has to act.
 */
import type { AdStatus } from '@encomendo/api'
import { IconCircleX, IconClock, IconFlag, IconPencil, IconPlayerPause, IconPlayerPlay } from '@encomendo/ui'
import { computed } from 'vue'

import { statusWord } from '../labels'

const props = defineProps<{ status: AdStatus }>()

const looks = {
  draft: { tone: 'neutral', icon: IconPencil },
  in_review: { tone: 'waiting', icon: IconClock },
  active: { tone: 'ready', icon: IconPlayerPlay },
  paused: { tone: 'planned', icon: IconPlayerPause },
  ended: { tone: 'delivered', icon: IconFlag },
  rejected: { tone: 'alert', icon: IconCircleX },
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
.badge--ready { background: var(--enc-status-ready-fill); color: var(--enc-status-ready-text); }
.badge--alert { background: var(--enc-status-alert-fill); color: var(--enc-status-alert-text); }
.badge--delivered { background: var(--enc-status-delivered-fill); color: var(--enc-status-delivered-text); }
.badge--neutral {
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
}
</style>
