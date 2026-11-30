<script setup lang="ts">
/**
 * ActivityList shows the entries grouped under "Hoje", "Ontem" or the date,
 * the days being the store's own (its time zone, not the viewer's).
 */
import type { AuditEntry } from '@encomendo/api'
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
    <section
      v-for="group in groups"
      :key="group.day"
      class="day"
    >
      <h2>{{ group.title }}</h2>
      <ul>
        <ActivityEntry
          v-for="entry in group.entries"
          :key="entry.id"
          :entry="entry"
          :assembly="assembly"
          :time-zone="timeZone"
        />
      </ul>
    </section>
  </div>
</template>

<style scoped>
.days {
  display: flex;
  flex-direction: column;
  gap: 20px;
  width: 100%;
}
.day {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
h2 {
  margin: 0;
  font-size: 15px;
}
ul {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
</style>
