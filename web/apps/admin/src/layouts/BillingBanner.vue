<script setup lang="ts">
/**
 * BillingBanner is the notice at the top of every screen of the store about the
 * Encomendo subscription (ADR 0049, design document "Banners"). The Dono sees
 * the trial ending (3 days or less, saying what happens after it), a past-due
 * invoice and a marked cancel (from 7 days before), each with its action, which
 * opens Configurações › Plano. Everyone else sees only the two that concern
 * them, as a line to pass to the Dono. It reads the plan the menu already holds,
 * decides nothing, and hides on the Plano screen itself.
 */
import { BaseButton, IconAlertTriangle } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { usePermission } from '../composables/usePermission'
import { formatCivilDate, formatDays, storeDay } from '../format'
import { daysBetween, planLabel } from '../features/settings/plan/labels'
import { useStoreFeaturesStore } from '../stores/storeFeatures'

const features = useStoreFeaturesStore()
const { plan, timeZone } = storeToRefs(features)
const owner = usePermission('billing:manage')
const route = useRoute()
const router = useRouter()

/** The trial's banner shows at 3 days and at 1 day; any day in between reads the same, so it shows from 3 days on. */
const trialWindow = 3
/** A marked cancel shows from 7 days before it takes effect. */
const cancelWindow = 7

interface Banner {
  text: string
  action?: string
}

const banner = computed<Banner | null>(() => {
  const current = plan.value
  if (current === null || route.name === 'plan') return null
  const today = storeDay(timeZone.value)
  const day = (value: string | undefined): string => (value === undefined ? '' : formatCivilDate(value))
  if (current.state === 'past_due') {
    return owner.value
      ? { text: `Fatura do Encomendo vencida. Pague até ${day(current.graceEndsAt)} para não suspender a loja.`, action: 'Pagar' }
      : { text: 'A fatura do Encomendo desta loja está vencida. Avise o Dono da loja.' }
  }
  if (current.cancelOn !== undefined && daysBetween(today, current.cancelOn) <= cancelWindow) {
    return owner.value
      ? { text: `Assinatura cancelada: a loja fica suspensa em ${day(current.cancelOn)}.`, action: 'Manter a assinatura' }
      : { text: `A assinatura do Encomendo desta loja termina em ${day(current.cancelOn)}. Fale com o Dono da loja.` }
  }
  if (!owner.value || current.state !== 'trialing' || current.trialEndsAt === undefined) return null
  const left = daysBetween(today, current.trialEndsAt)
  if (left > trialWindow) return null
  const ends = left <= 0 ? 'termina hoje' : `termina em ${formatDays(left)}`
  if (current.pendingChange !== undefined) return { text: `Seu teste grátis ${ends}. Depois dele: ${planLabel(current.pendingChange)}.`, action: 'Ver plano' }
  return { text: `Seu teste grátis ${ends}. Sem escolher um plano, a loja passa ao Básico e os anúncios são desligados.`, action: 'Ver planos' }
})
</script>

<template>
  <div
    v-if="banner"
    class="billing-banner"
    role="status"
  >
    <IconAlertTriangle
      :size="18"
      aria-hidden="true"
    />
    <p>{{ banner.text }}</p>
    <BaseButton
      v-if="banner.action"
      @click="router.push({ name: 'plan' })"
    >
      {{ banner.action }}
    </BaseButton>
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
@media (max-width: 640px) {
  .billing-banner > .enc-button {
    flex: 1 1 100%;
  }
}
</style>
