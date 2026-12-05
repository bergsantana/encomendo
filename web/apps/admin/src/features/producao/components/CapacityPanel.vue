<script setup lang="ts">
/**
 * CapacityPanel is the capacity of this week, on "Quadro" beside the queue it
 * limits (admin v2): "12 de 40 unidades" for "Semana de {seg} a {dom}", a bar
 * of how much of it is used, and "Ver as próximas semanas" to "Semanas". A
 * store with no weekly capacity says there is no limit and, for the Dono,
 * links to Configurações. The units and the capacity are the API's plan;
 * nothing is worked out here but the width of the bar.
 */
import type { ProductionWeeks } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import { noCapacityMessage, weekTitle, weekUsed } from '../labels'

const props = defineProps<{
  weeks: ProductionWeeks
  /** canConfigure shows the link to Configurações, which only the Dono opens. */
  canConfigure: boolean
}>()

const emit = defineEmits<{ seeWeeks: [] }>()

const current = computed(() => props.weeks.weeks[0] ?? null)
/** filled is the share of the week's capacity in use, capped at the whole bar; null when there is no limit. */
const filled = computed(() => {
  const capacity = props.weeks.capacity
  if (current.value === null || capacity === null || capacity <= 0) return null
  return Math.min(100, Math.round((current.value.used / capacity) * 100))
})
</script>

<template>
  <PageSection
    v-if="current"
    class="capacity"
    title="Capacidade desta semana"
    surface
  >
    <template #actions>
      <BaseButton
        variant="quiet"
        @click="emit('seeWeeks')"
      >
        Ver as próximas semanas
      </BaseButton>
    </template>
    <p class="figure enc-number">
      {{ weekUsed(current.used, weeks.capacity) }}
    </p>
    <div
      v-if="filled !== null"
      class="meter"
      aria-hidden="true"
    >
      <span :style="{ width: `${filled}%` }" />
    </div>
    <p class="muted">
      {{ weekTitle(current) }}
    </p>
    <p
      v-if="weeks.capacity === null"
      class="muted"
    >
      <template v-if="canConfigure">
        {{ noCapacityMessage }} <RouterLink :to="{ name: 'settings' }">Configurações</RouterLink>.
      </template>
      <template v-else>
        {{ noCapacityMessage }} Configurações.
      </template>
    </p>
  </PageSection>
</template>

<style scoped>
.capacity {
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
.figure {
  font-size: var(--enc-text-stat, 28px);
  line-height: 1.15;
}
.muted {
  color: var(--enc-ink-secondary);
}
.meter {
  height: 8px;
  overflow: hidden;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-hairline);
}
.meter > span {
  display: block;
  height: 100%;
  background: var(--enc-ink);
}
</style>
