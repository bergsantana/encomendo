<script setup lang="ts">
/**
 * PlanUpsell is what a screen shows in place of a feature the store's plan
 * does not include (Básico, ADR 0049): Anúncios, Interessados and Campanhas de
 * WhatsApp. The Dono gets "Ver planos", which opens Configurações › Plano;
 * everyone else is told to talk to the Dono. It never says what was paused or
 * why beyond the plan: that is on the ad's own page.
 */
import { BaseButton } from '@encomendo/ui'
import { useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'

const canManage = usePermission('billing:manage')
const router = useRouter()
</script>

<template>
  <div
    class="upsell"
    role="status"
  >
    <p>Anúncios, Interessados e Campanhas de WhatsApp estão nos planos Profissional e Avançado.</p>
    <BaseButton
      v-if="canManage"
      @click="router.push({ name: 'plan' })"
    >
      Ver planos
    </BaseButton>
    <p
      v-else
      class="muted"
    >
      Fale com o Dono da loja.
    </p>
  </div>
</template>

<style scoped>
.upsell {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
</style>
