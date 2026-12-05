<script setup lang="ts">
/**
 * CampaignStatusBadge shows a campaign's status as icon + word: Rascunho and
 * Cancelada (neutral), Enviando (waiting, the worker has the next move) and
 * Enviada (delivered, finished).
 */
import type { CampaignStatus } from '@encomendo/api'
import { IconBan, IconFlag, IconPencil, IconPlayerPlay } from '@encomendo/ui'
import { computed } from 'vue'

import { campaignStatusWord } from '../labels'
import ToneBadge from './ToneBadge.vue'

const props = defineProps<{ status: CampaignStatus }>()

const looks = {
  draft: { tone: 'neutral', icon: IconPencil },
  sending: { tone: 'waiting', icon: IconPlayerPlay },
  sent: { tone: 'delivered', icon: IconFlag },
  cancelled: { tone: 'neutral', icon: IconBan },
} as const

const look = computed(() => looks[props.status])
</script>

<template>
  <ToneBadge
    :tone="look.tone"
    :icon="look.icon"
    :word="campaignStatusWord[status]"
    :status="status"
  />
</template>
