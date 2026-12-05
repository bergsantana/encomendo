<script setup lang="ts">
/**
 * WeeksView is "Semanas": the next six weeks, "Semana de {seg} a {dom}", how
 * many units each one uses of the capacity and which jobs fall in it; this
 * week first, marked "Esta semana". Without a capacity it says there is no
 * limit and, for the Dono, links to Configurações. The units, the weeks and
 * the capacity are the API's plan; nothing is worked out here.
 */
import type { ProductionWeeks } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { emptyWeekMessage, loadingMessage, noCapacityMessage, weekJob, weekTitle, weekUsed } from '../labels'

defineProps<{
  weeks: ProductionWeeks | null
  loading: boolean
  error: string | null
  /** canConfigure shows the link to Configurações, which only the Dono opens. */
  canConfigure: boolean
}>()

const emit = defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="weeks">
    <div
      v-if="error"
      class="alert"
    >
      <p role="alert">
        {{ error }}
      </p>
      <BaseButton @click="emit('retry')">
        Tentar de novo
      </BaseButton>
    </div>
    <p
      v-else-if="weeks === null && loading"
      class="muted"
    >
      {{ loadingMessage }}
    </p>

    <template v-if="weeks">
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

      <ol class="list">
        <li
          v-for="(week, index) in weeks.weeks"
          :key="week.start"
        >
          <PageSection
            class="week"
            :title="weekTitle(week)"
            surface
          >
            <template
              v-if="index === 0"
              #actions
            >
              <span class="now">Esta semana</span>
            </template>
            <p class="enc-number">
              {{ weekUsed(week.used, weeks.capacity) }}
            </p>
            <ul
              v-if="week.jobs.length > 0"
              class="jobs"
            >
              <li
                v-for="job in week.jobs"
                :key="job.orderItemId"
              >
                {{ weekJob(job) }}
              </li>
            </ul>
            <p
              v-else
              class="muted"
            >
              {{ emptyWeekMessage }}
            </p>
          </PageSection>
        </li>
      </ol>
    </template>
  </div>
</template>

<style scoped>
.weeks {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.alert p {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
/* Six sheets, two to a row where they fit (the v2 weeks), one under the other on a phone. */
.list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 320px), 1fr));
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
.list > li {
  display: flex;
  min-width: 0;
}
.week {
  flex: 1 1 auto;
  gap: var(--enc-space-2);
}
/* Selection, not status: the accent marks the current week. */
.now {
  padding: 0 6px;
  border-radius: var(--enc-radius-badge);
  box-shadow: inset 0 0 0 2px var(--enc-accent);
  font-weight: 600;
}
.jobs {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 0;
  padding-left: 18px;
}
.jobs li {
  overflow-wrap: anywhere;
}
</style>
