<script setup lang="ts">
/**
 * PlanStatus is the top of Configurações › Plano: where the subscription
 * stands, in icon and word, with the sentence for it and its one action. One
 * of: the trial (nothing chosen, or a plan chosen), paid and on time, a change
 * marked, a cancel marked, past due, suspended or cancelled. The state, the
 * dates, the prices and the rates are the API's; the sentences are the design
 * document's ("Planos e assinatura (ADR 0049)", Status). It emits what the
 * Dono asks and decides nothing.
 */
import type { Billing, BillingInvoice } from '@encomendo/api'
import { BaseButton, IconAlertCircle, IconBan, IconCircleCheck, IconClock, IconClockExclamation } from '@encomendo/ui'
import { computed } from 'vue'

import PaymentTag from '../../../components/PaymentTag.vue'
import { formatCivilDate, formatFeeRate } from '../../../format'
import { cycleWord, daysLeft, money, offerFor, planLabel, planName } from './labels'

const props = defineProps<{
  billing: Billing
  /** today is the store's day, for "faltam {n} dias". */
  today: string
  busy: boolean
}>()

const emit = defineEmits<{
  choosePlan: []
  pay: [invoice: BillingInvoice]
  keepPlan: []
  keep: []
}>()

type Situation = 'suspended' | 'cancelled' | 'cancel_pending' | 'past_due' | 'trial' | 'active'

const situation = computed<Situation>(() => {
  const { state, cancelOn } = props.billing
  if (state === 'suspended') return 'suspended'
  if (state === 'cancelled') return 'cancelled'
  if (cancelOn !== undefined) return 'cancel_pending'
  if (state === 'past_due') return 'past_due'
  return state === 'trialing' ? 'trial' : 'active'
})

const tag = computed(() => {
  switch (situation.value) {
    case 'suspended':
      return { label: 'Suspensa', icon: IconBan, tone: 'alert' as const }
    case 'cancelled':
      return { label: 'Cancelada', icon: IconBan, tone: 'neutral' as const }
    case 'cancel_pending':
      return { label: 'Cancelamento marcado', icon: IconClockExclamation, tone: 'waiting' as const }
    case 'past_due':
      return { label: 'Fatura vencida', icon: IconAlertCircle, tone: 'alert' as const }
    case 'trial':
      return { label: 'Teste grátis', icon: IconClock, tone: 'planned' as const }
    default:
      return { label: 'Em dia', icon: IconCircleCheck, tone: 'ready' as const }
  }
})

const date = (day: string | undefined): string => (day === undefined ? '' : formatCivilDate(day))
const openInvoice = computed(() => props.billing.openInvoices[0])
const pending = computed(() => props.billing.pendingChange)
const current = computed(() => offerFor(props.billing.plans, props.billing))
const basic = computed(() => offerFor(props.billing.plans, { plan: 'basico', cycle: 'monthly' }))
const chosen = computed(() => (pending.value === undefined ? undefined : offerFor(props.billing.plans, pending.value)))
const trialLeft = computed(() => (props.billing.trialEndsAt === undefined ? '' : `faltam ${daysLeft(props.today, props.billing.trialEndsAt)}`))
/** firstInvoiceDay is the day the first invoice of a chosen plan is due: the day the trial ends. */
const firstInvoiceDay = computed(() => pending.value?.effectiveOn ?? props.billing.trialEndsAt)
</script>

<template>
  <div class="status">
    <PaymentTag
      :label="tag.label"
      :icon="tag.icon"
      :tone="tag.tone"
    />

    <template v-if="situation === 'suspended'">
      <p>Loja suspensa por falta de pagamento desde {{ date(billing.graceEndsAt) }}. Pague a fatura para reativar na hora. Seus dados estão guardados.</p>
    </template>

    <template v-else-if="situation === 'cancelled'">
      <p>Assinatura cancelada em {{ date(billing.cancelOn) }}. A loja está suspensa e os dados estão guardados. Escolha um plano e pague a fatura para reativar.</p>
    </template>

    <template v-else-if="situation === 'cancel_pending'">
      <p v-if="billing.state === 'trialing'">
        Assinatura cancelada: o teste termina em {{ date(billing.cancelOn) }} e a loja fica suspensa. Nada é cobrado.
      </p>
      <p v-else>
        Assinatura cancelada: a loja continua funcionando até {{ date(billing.cancelOn) }}. Depois disso, a loja fica suspensa e os dados ficam guardados.
      </p>
    </template>

    <template v-else-if="situation === 'past_due'">
      <p>Fatura vencida em {{ date(openInvoice?.dueOn) }}. Pague até {{ date(billing.graceEndsAt) }} para a loja não ser suspensa.</p>
    </template>

    <template v-else-if="situation === 'trial'">
      <template v-if="chosen === undefined || pending === undefined">
        <p>Teste grátis do Profissional: {{ trialLeft }} (até {{ date(billing.trialEndsAt) }}).</p>
        <p v-if="basic">
          Depois do teste: Básico mensal, {{ money(basic.priceCents) }} por mês e taxa de {{ formatFeeRate(basic.feeBasisPoints) }} por venda online. Anúncios, Interessados e Campanhas de WhatsApp são desligados, e os anúncios no ar são pausados. Escolha um plano para manter tudo.
        </p>
      </template>
      <template v-else>
        <p>
          Teste grátis do Profissional: {{ trialLeft }} (até {{ date(billing.trialEndsAt) }}). Depois do teste: {{ planLabel(pending) }}, {{ money(chosen.priceCents) }}; a primeira fatura vence em {{ date(firstInvoiceDay) }}.
        </p>
      </template>
    </template>

    <template v-else>
      <p v-if="current">
        Plano {{ planName(billing.plan) }} · {{ cycleWord(billing.cycle) }} · taxa de {{ formatFeeRate(current.feeBasisPoints) }} por venda online. Próxima fatura em {{ date(billing.periodEnd) }} ({{ money(current.priceCents) }}).
      </p>
      <p v-else>
        Plano {{ planName(billing.plan) }} · {{ cycleWord(billing.cycle) }}.
      </p>
    </template>

    <p v-if="pending && situation === 'active'">
      Muda para {{ planLabel(pending) }} em {{ date(pending.effectiveOn) }}.
    </p>

    <div class="buttons">
      <BaseButton
        v-if="situation === 'trial' && chosen === undefined"
        variant="primary"
        @click="emit('choosePlan')"
      >
        Escolher plano
      </BaseButton>
      <BaseButton
        v-if="situation === 'cancelled'"
        variant="primary"
        @click="emit('choosePlan')"
      >
        Escolher plano
      </BaseButton>
      <BaseButton
        v-if="(situation === 'past_due' || situation === 'suspended') && openInvoice"
        variant="primary"
        @click="emit('pay', openInvoice)"
      >
        Pagar
      </BaseButton>
      <BaseButton
        v-if="pending && (situation === 'trial' || situation === 'active' || situation === 'past_due')"
        :disabled="busy"
        @click="emit('keepPlan')"
      >
        Manter o plano atual
      </BaseButton>
      <BaseButton
        v-if="situation === 'cancel_pending'"
        :disabled="busy"
        @click="emit('keep')"
      >
        Manter a assinatura
      </BaseButton>
    </div>
  </div>
</template>

<style scoped>
.status {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
@media (max-width: 640px) {
  .buttons {
    align-self: stretch;
  }
  .buttons > .enc-button {
    flex: 1 1 100%;
  }
}
</style>
