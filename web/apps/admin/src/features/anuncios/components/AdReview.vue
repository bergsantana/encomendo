<script setup lang="ts">
/**
 * AdReview is "Revise antes de criar", the last thing before "Criar anúncio":
 * what the ad shows, its name and kind, the budget, the region, the dates and
 * the planned total, each as the store typed it and the server's total as it
 * answered. Nothing here is worked out; it is the draft read back, in the order
 * the three steps asked it.
 */
import type { AdBudgetPlan } from '@encomendo/api'
import { computed } from 'vue'

import { formatCivilDate, formatMoney } from '../../../format'
import { kindWord } from '../labels'
import { budgetCents, defaultName, type NewAdDraft, planSentence } from '../newAdForm'

const props = defineProps<{
  draft: NewAdDraft
  plan: AdBudgetPlan | null
}>()

const target = computed(() => defaultName(props.draft))
const budget = computed(() => {
  const cents = budgetCents(props.draft)
  return cents === null ? null : `${formatMoney(cents, 'BRL')} por dia`
})
const region = computed(() => {
  const city = props.draft.city
  return city === null ? null : `${[city.name, city.region].filter(Boolean).join(', ')} · ${props.draft.radiusKm} km`
})
const dates = computed(() => {
  const start = props.draft.start === '' ? null : formatCivilDate(props.draft.start)
  if (start === null) return null
  return props.draft.noEnd || props.draft.end === '' ? `Desde ${start}` : `${start} a ${formatCivilDate(props.draft.end)}`
})
const total = computed(() => planSentence(props.draft, props.plan))
</script>

<template>
  <dl class="review">
    <div>
      <dt>O que mostra</dt>
      <dd>{{ target }}</dd>
    </div>
    <div>
      <dt>Nome do anúncio</dt>
      <dd>{{ draft.name }}</dd>
    </div>
    <div>
      <dt>Tipo</dt>
      <dd>{{ kindWord[draft.kind] }}</dd>
    </div>
    <div v-if="budget">
      <dt>Orçamento</dt>
      <dd class="enc-number">
        {{ budget }}
      </dd>
    </div>
    <div v-if="region">
      <dt>Região</dt>
      <dd>{{ region }}</dd>
    </div>
    <div v-if="dates">
      <dt>Datas</dt>
      <dd>{{ dates }}</dd>
    </div>
    <div v-if="total">
      <dt>Total</dt>
      <dd class="enc-number strong">
        {{ total }}
      </dd>
    </div>
  </dl>
</template>

<style scoped>
.review {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  margin: 0;
}
dt {
  color: var(--enc-ink-secondary);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.strong {
  font-weight: 700;
}
</style>
