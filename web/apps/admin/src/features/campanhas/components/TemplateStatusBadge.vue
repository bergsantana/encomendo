<script setup lang="ts">
/**
 * TemplateStatusBadge shows Meta's review of a template as icon + word:
 * Em análise (waiting, Meta has the next move), Aprovado (ready), Recusado and
 * Desativado (alert, final), Pausado (planned, may come back).
 */
import type { MessageTemplateStatus } from '@encomendo/api'
import { IconBan, IconCircleCheck, IconCircleX, IconClock, IconPlayerPause } from '@encomendo/ui'
import { computed } from 'vue'

import { templateStatusWord } from '../labels'
import ToneBadge from './ToneBadge.vue'

const props = defineProps<{ status: MessageTemplateStatus }>()

const looks = {
  pending: { tone: 'waiting', icon: IconClock },
  approved: { tone: 'ready', icon: IconCircleCheck },
  rejected: { tone: 'alert', icon: IconCircleX },
  paused: { tone: 'planned', icon: IconPlayerPause },
  disabled: { tone: 'alert', icon: IconBan },
} as const

const look = computed(() => looks[props.status])
</script>

<template>
  <ToneBadge
    :tone="look.tone"
    :icon="look.icon"
    :word="templateStatusWord[status]"
    :status="status"
  />
</template>
