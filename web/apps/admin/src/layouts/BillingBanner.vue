<script setup lang="ts">
/**
 * BillingBanner is the notice at the top of every screen of the store about the
 * Encomendo subscription (ADR 0049, design document "Banners"). The Dono sees
 * the trial ending (3 days or less, saying what happens after it), a past-due
 * invoice and a marked cancel (from 7 days before), each with its action, a
 * link to Configurações › Plano. Everyone else sees only the two that concern
 * them, as a line to pass to the Dono. It reads the plan the menu already
 * holds, whose days left are the backend's, decides nothing, and hides on the
 * Plano screen itself and once the store is suspended or cancelled (the Dono
 * then lands on Plano; everyone else on the blocking screen).
 */
import { IconAlertTriangle } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { useRoute } from 'vue-router'

import { usePermission } from '../composables/usePermission'
import { formatCivilDate, formatDays } from '../format'
import { planLabel } from '../features/settings/plan/labels'
import { useStoreFeaturesStore } from '../stores/storeFeatures'

const features = useStoreFeaturesStore()
const { plan } = storeToRefs(features)
const owner = usePermission('billing:manage')
const route = useRoute()

/** The trial's banner shows at 3 days and at 1 day; any day in between reads the same, so it shows from 3 days on. */
const trialWindow = 3
/** A marked cancel shows from 7 days before it takes effect. */
const cancelWindow = 7

interface Banner {
  text: string
  action?: string
  /** tone is `alert` for a past-due invoice, as Plano's own tag, and `waiting` otherwise. */
  tone: 'alert' | 'waiting'
}

const banner = computed<Banner | null>(() => {
  const current = plan.value
  if (current === null || route.name === 'plan' || current.unpaid || current.state === 'suspended' || current.state === 'cancelled') return null
  const day = (value: string | undefined): string => (value === undefined ? '' : formatCivilDate(value))
  if (current.state === 'past_due') {
    return owner.value
      ? { text: `Fatura do Encomendo vencida. Pague até ${day(current.graceEndsAt)} para não suspender a loja.`, action: 'Pagar', tone: 'alert' }
      : { text: 'A fatura do Encomendo desta loja está vencida. Avise o Dono da loja.', tone: 'alert' }
  }
  if (current.cancelDaysLeft !== undefined && current.cancelDaysLeft <= cancelWindow) {
    return owner.value
      ? { text: `Assinatura cancelada: a loja fica suspensa em ${day(current.cancelOn)}.`, action: 'Manter a assinatura', tone: 'waiting' }
      : { text: `A assinatura do Encomendo desta loja termina em ${day(current.cancelOn)}. Fale com o Dono da loja.`, tone: 'waiting' }
  }
  const left = current.trialDaysLeft
  if (!owner.value || current.state !== 'trialing' || left === undefined || left > trialWindow) return null
  const ends = left === 0 ? 'termina hoje' : `termina em ${formatDays(left)}`
  if (current.pendingChange !== undefined) return { text: `Seu teste grátis ${ends}. Depois dele: ${planLabel(current.pendingChange)}.`, action: 'Ver plano', tone: 'waiting' }
  return { text: `Seu teste grátis ${ends}. Sem escolher um plano, a loja passa ao Básico e os anúncios são desligados.`, action: 'Ver planos', tone: 'waiting' }
})
</script>

<template>
  <div
    v-if="banner"
    class="billing-banner"
    :data-tone="banner.tone"
    role="status"
  >
    <IconAlertTriangle
      :size="18"
      aria-hidden="true"
    />
    <p>{{ banner.text }}</p>
    <RouterLink
      v-if="banner.action"
      class="billing-banner__action"
      :to="{ name: 'plan' }"
    >
      {{ banner.action }}
    </RouterLink>
  </div>
</template>

<style scoped>
.billing-banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  margin-bottom: var(--enc-space-4);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-status-waiting-text);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
  font-weight: 600;
}
.billing-banner svg {
  flex: none;
}
.billing-banner p {
  flex: 1 1 240px;
  margin: 0;
}
.billing-banner[data-tone='alert'] {
  border-color: var(--enc-status-alert-text);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
}
/* A link that looks like the secondary button: it goes somewhere, so it is a link (web/CLAUDE.md). */
.billing-banner__action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.billing-banner__action:hover {
  background: var(--enc-hover);
}
.billing-banner__action:active {
  background: var(--enc-pressed);
}
@media (max-width: 640px) {
  .billing-banner__action {
    flex: 1 1 100%;
  }
}
</style>
