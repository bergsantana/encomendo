<script setup lang="ts">
/**
 * PlanSection is "Plano" in Configurações, first on the screen and only for the
 * Dono (`billing:manage`, ADR 0049): one line about the plan and the link to
 * the Plano screen, where the plans, the invoices and the cancel live. It reads
 * the plan the menu already holds, so it adds no call, and it is not drawn while
 * billing is off (the plan read answered 404).
 */
import { PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { planLabel } from './labels'

const features = useStoreFeaturesStore()
const { plan, planRead } = storeToRefs(features)
const canManage = usePermission('billing:manage')

const line = computed(() => {
  const current = plan.value
  if (current === null) return ''
  if (current.state === 'trialing') return 'Teste grátis do Profissional.'
  return `Plano ${planLabel(current)}.`
})
</script>

<template>
  <PageSection
    v-if="canManage && planRead === 'on'"
    id="plano"
    title="Plano"
    aria-label="Plano"
  >
    <p class="line">
      {{ line }}
      <RouterLink :to="{ name: 'plan' }">
        Ver plano e faturas
      </RouterLink>
    </p>
  </PageSection>
</template>

<style scoped>
.line {
  margin: 0;
}
</style>
