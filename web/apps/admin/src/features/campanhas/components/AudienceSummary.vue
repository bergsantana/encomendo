<script setup lang="ts">
/**
 * AudienceSummary is the live count under "Quem recebe": how many people will
 * receive, who was left out and why, the estimated cost and how long the send
 * takes. Every number is the server's (`AudiencePreview`); the screen words them
 * and never adds up people or money. Every cost says "estimado": the real one
 * is on Meta's bill.
 */
import type { AudiencePreview } from '@encomendo/api'

import { formatMoney } from '../../../format'
import { formatCount } from '../labels'

defineProps<{
  preview: AudiencePreview | null
  /** loading is true while the server counts again, so the numbers shown may be one choice behind. */
  loading: boolean
  error: string | null
}>()

function recipientsWord(preview: AudiencePreview): string {
  if (preview.inAudience === 0) return 'Ninguém com aceite neste público.'
  if (preview.recipients === 0) return 'Ninguém vai receber.'
  return preview.recipients === 1 ? '1 pessoa vai receber.' : `${formatCount(preview.recipients)} pessoas vão receber.`
}

function skippedWord(count: number, why: string): string {
  return `${formatCount(count)} ${count === 1 ? 'ficou de fora' : 'ficaram de fora'} porque ${why}`
}
</script>

<template>
  <div
    class="summary"
    aria-live="polite"
  >
    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>
    <p
      v-else-if="loading && preview === null"
      class="muted"
    >
      Contando quem recebe…
    </p>
    <template v-if="preview">
      <p class="strong">
        {{ recipientsWord(preview) }}
      </p>
      <p
        v-if="preview.skippedRecent > 0"
        class="muted"
      >
        {{ skippedWord(preview.skippedRecent, preview.skippedRecent === 1 ? 'recebeu uma campanha nos últimos 7 dias.' : 'receberam uma campanha nos últimos 7 dias.') }}
      </p>
      <p
        v-if="preview.skippedNoName > 0"
        class="muted"
      >
        {{ skippedWord(preview.skippedNoName, 'não sabemos o primeiro nome.') }}
      </p>
      <template v-if="preview.recipients > 0">
        <p class="strong enc-number">
          Custo estimado: {{ formatMoney(preview.estimatedCost.cents, preview.estimatedCost.currency) }}
        </p>
        <p class="muted">
          {{ formatMoney(preview.costPerMessage.cents, preview.costPerMessage.currency) }} por mensagem entregue, cobrado pela Meta na conta do WhatsApp da loja.
        </p>
        <p
          v-if="preview.sendingDays > 1"
          class="muted"
        >
          Com o limite atual da Meta ({{ formatCount(preview.messagingLimit ?? 0) }} pessoas por dia), o envio leva {{ preview.sendingDays }} dias.
        </p>
      </template>
      <p class="muted">
        As mensagens saem entre 9h e 20h.
      </p>
    </template>
  </div>
</template>

<style scoped>
.summary {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
