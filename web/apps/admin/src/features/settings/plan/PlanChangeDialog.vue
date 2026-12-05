<script setup lang="ts">
/**
 * PlanChangeDialog is "Mudar de plano": what choosing a plan does, in words,
 * from the backend's preview (`PlanChangePreview`), and the two buttons that go
 * on or back. An upgrade is at once, with today's charge or none when it is
 * under R$ 5,00; a downgrade or a cycle change waits for the end of the paid
 * period; during the trial the plan starts when the trial ends. A cancelled
 * store has no preview: choosing a plan makes the reactivation invoice for the
 * catalogue's whole price. Moving to Básico adds the warning about paused ads
 * and cancelled campaigns. Every amount, date and rate is the API's. A sheet on
 * the phone.
 */
import type { Billing, PlanChangePreview, PlanChoice } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed } from 'vue'

import { formatCivilDate, formatDays, formatFeeRate } from '../../../format'
import { cycleWord, daysBetween, money, offerFor, planLabel, planName } from './labels'

const props = defineProps<{
  choice: PlanChoice
  billing: Billing
  /** preview is null while it loads, and for a reactivation, which has none. */
  preview: PlanChangePreview | null
  loading: boolean
  /** previewError is why no preview came; the dialog then only offers "Voltar". */
  previewError: string | null
  /** changeError is why the confirmation was refused. */
  changeError: string | null
  changing: boolean
  /** today is the store's day, for "os {n} dias que faltam". */
  today: string
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()

const date = (day: string | undefined): string => (day === undefined ? '' : formatCivilDate(day))
const reactivation = computed(() => props.billing.state === 'cancelled')
const offer = computed(() => offerFor(props.billing.plans, props.choice))
const price = computed(() => (offer.value === undefined ? '' : money(offer.value.priceCents)))
const daysToEnd = computed(() => (props.billing.periodEnd === undefined ? null : Math.max(0, daysBetween(props.today, props.billing.periodEnd))))
/** chargeToday is "Você paga hoje R$ 30,00 pelos 20 dias que faltam até 25/12/2026.": the amount is the preview's, the days a display of two dates. */
const chargeToday = computed(() => {
  const amount = props.preview === null ? '' : money(props.preview.chargeCents)
  const span = daysToEnd.value === null ? '' : ` pelos ${formatDays(daysToEnd.value)} que faltam até ${date(props.billing.periodEnd)}`
  return `Você paga hoje ${amount}${span}.`
})
const removes = computed(() => (props.preview?.removesFeatures.length ?? 0) > 0)

/** confirmLabel is the button that does it: its word follows what the change is. */
const confirmLabel = computed(() => {
  if (reactivation.value) return 'Gerar fatura'
  switch (props.preview?.effective) {
    case 'now':
      return 'Mudar agora'
    case 'period_end':
      return 'Marcar mudança'
    default:
      return 'Escolher'
  }
})
const canConfirm = computed(() => (reactivation.value || props.preview !== null) && !props.changing)
</script>

<template>
  <BaseDialog
    title="Mudar de plano"
    @close="emit('close')"
  >
    <div class="change">
      <p
        v-if="loading"
        role="status"
        class="muted"
      >
        Calculando a mudança…
      </p>
      <p
        v-else-if="previewError"
        role="alert"
        class="error"
      >
        {{ previewError }}
      </p>

      <template v-else-if="reactivation">
        <p>Reativar a loja no {{ planLabel(choice) }}: {{ price }}. A loja volta a funcionar assim que o pagamento for confirmado.</p>
      </template>

      <template v-else-if="preview?.effective === 'now'">
        <p>
          Mudar para {{ planName(choice.plan) }} agora.
          <template v-if="preview.waived">
            Sem cobrança extra: a diferença é menor que R$ 5,00.
          </template>
          <template v-else>
            {{ chargeToday }}
          </template>
          A taxa por venda passa a {{ formatFeeRate(preview.feeBasisPoints) }} agora.
        </p>
      </template>

      <template v-else-if="preview?.effective === 'period_end'">
        <p>Mudar para {{ planName(choice.plan) }} {{ cycleWord(choice.cycle) }} em {{ date(preview.effectiveOn) }}, no fim do período já pago. Até lá nada muda.</p>
        <p v-if="removes">
          No Básico, os anúncios no ar são pausados e as campanhas agendadas, canceladas. Interessados, campanhas e resultados ficam guardados.
        </p>
        <p v-if="choice.cycle === 'yearly'">
          O ciclo anual começa na próxima fatura, em {{ date(preview.effectiveOn) }}: {{ price }} por ano.
        </p>
      </template>

      <template v-else-if="preview?.effective === 'trial_end'">
        <p>Durante o teste, o plano escolhido começa quando o teste acabar, em {{ date(preview.effectiveOn ?? billing.trialEndsAt) }}. A primeira fatura vence nesse dia: {{ price }}.</p>
        <p v-if="removes">
          No Básico, os anúncios no ar são pausados e as campanhas agendadas, canceladas. Interessados, campanhas e resultados ficam guardados.
        </p>
      </template>

      <p
        v-if="changeError"
        role="alert"
        class="error"
      >
        {{ changeError }}
      </p>

      <div class="buttons enc-sheet-actions">
        <BaseButton
          v-if="!previewError"
          variant="primary"
          :disabled="!canConfirm"
          @click="emit('confirm')"
        >
          {{ changing ? 'Aguarde…' : confirmLabel }}
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.change {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
