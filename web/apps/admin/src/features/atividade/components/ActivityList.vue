<script setup lang="ts">
/**
 * ActivityList shows the entries grouped under "Hoje", "Ontem" or the date,
 * the days being the store's own (its time zone, not the viewer's).
 */
import type { AuditEntry } from '@encomendo/api'
import { PageSection } from '@encomendo/ui'
import { computed } from 'vue'

import { groupByDay } from '../days'
import ActivityEntry from './ActivityEntry.vue'

const props = defineProps<{
  entries: readonly AuditEntry[]
  assembly: string
  timeZone?: string
}>()

const groups = computed(() => groupByDay(props.entries, props.timeZone))
</script>

<template>
  <div class="days">
    <PageSection
      v-for="group in groups"
      :key="group.day"
      :title="group.title"
      surface
    >
      <ul>
        <ActivityEntry
          v-for="entry in group.entries"
          :key="entry.id"
          :entry="entry"
          :assembly="assembly"
          :time-zone="timeZone"
        />
      </ul>
    </PageSection>
  </div>
</template>

<style scoped>
.days {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
}
ul {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
</style>
