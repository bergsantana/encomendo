<script setup lang="ts">
/**
 * PlanChangeDialog is "Mudar de plano": what choosing a plan does, in words,
 * from the backend's preview (`PlanChangePreview`), and the two buttons that go
 * on or back. An upgrade is at once, with today's charge or none when it is
 * under R$ 5,00; a downgrade or a cycle change waits for the end of the paid
 * period; during the trial the plan starts when the trial ends. With the
 * period unpaid (past due or suspended) the change is at once and the open
 * invoice is issued again at the new plan (`reissues`). A cancelled store has
 * no preview: choosing a plan makes the reactivation invoice for the
 * catalogue's whole price. Moving to Básico adds the warning about paused ads
 * and cancelled campaigns. Every amount, date, count of days and rate is the
 * API's. A sheet on the phone.
 */
import type { Billing, PlanChangePreview, PlanChoice } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed } from 'vue'

import { formatCivilDate, formatDays, formatFeeRate } from '../../../format'
import { cycleWord, money, offerFor, planLabel, planName } from './labels'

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
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()

const date = (day: string | undefined): string => (day === undefined ? '' : formatCivilDate(day))
const reactivation = computed(() => props.billing.state === 'cancelled')
const offer = computed(() => offerFor(props.billing.plans, props.choice))
const price = computed(() => (offer.value === undefined ? '' : money(offer.value.priceCents)))
/** chargeToday is "Você paga hoje R$ 30,00 pelos 20 dias que faltam até 25/12/2026.": the amount, the days and the date are the preview's. */
const chargeToday = computed(() => {
  const preview = props.preview
  if (preview === null) return ''
  const span = preview.daysLeft === undefined ? '' : ` pelos ${formatDays(preview.daysLeft)} que faltam até ${date(preview.until)}`
  return `Você paga hoje ${money(preview.chargeCents)}${span}.`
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

      <template v-else-if="preview?.reissues">
        <p>Mudar para {{ planLabel(choice) }} agora. A fatura em aberto é cancelada e emitida de novo nesse plano: {{ money(preview.chargeCents) }}, com o mesmo vencimento.</p>
        <p v-if="billing.state === 'suspended'">
          Pague a nova fatura para reativar a loja na hora.
        </p>
        <p v-else-if="billing.graceEndsAt">
          Pague-a até {{ date(billing.graceEndsAt) }} para a loja não ser suspensa.
        </p>
        <p v-if="removes">
          No Básico, os anúncios no ar são pausados e as campanhas agendadas, canceladas. Interessados, campanhas e resultados ficam guardados.
        </p>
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
