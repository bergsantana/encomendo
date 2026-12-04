<script setup lang="ts">
/**
 * LeadHistory is "Histórico": the Interessado's events, newest first, as the
 * server sent them (the newest 100). A form entry lists its answers as
 * "{pergunta}: {resposta}" and, when the form asked, the opt-in answer. Once the
 * data are erased the server leaves out answers and notes' text, and the lines
 * keep no name of the person. With more than 100 events it says only the newest
 * are shown.
 */
import type { LeadEntry } from '@encomendo/api'
import { RouterLink } from 'vue-router'

import { formatDate } from '../../../format'
import { formatTime } from '../../atividade/days'
import { entryWord, optInWord } from '../labels'

defineProps<{
  entries: readonly LeadEntry[]
  truncated: boolean
  timeZone: string | undefined
}>()
</script>

<template>
  <section
    class="history"
    aria-labelledby="history-heading"
  >
    <h2 id="history-heading">
      Histórico
    </h2>
    <ol>
      <li
        v-for="(entry, index) in entries"
        :key="index"
        :data-kind="entry.kind"
      >
        <p class="line">
          <RouterLink
            v-if="entry.kind === 'status' && entry.order"
            :to="{ name: 'order', params: { orderId: entry.order.orderId } }"
          >
            {{ entryWord(entry) }}
          </RouterLink>
          <span v-else>{{ entryWord(entry) }}</span>
        </p>
        <ul
          v-if="entry.answers && entry.answers.length > 0"
          class="answers"
        >
          <li
            v-for="answer in entry.answers"
            :key="answer.key"
          >
            {{ answer.label }}: {{ answer.value }}
          </li>
        </ul>
        <p
          v-if="entry.optIn !== undefined"
          class="answers"
        >
          {{ optInWord(entry.optIn) }}
        </p>
        <p class="when">
          {{ formatDate(entry.at, timeZone) }} {{ formatTime(entry.at, timeZone) }}
        </p>
      </li>
    </ol>
    <p
      v-if="truncated"
      class="when"
    >
      Mostrando os 100 eventos mais recentes.
    </p>
  </section>
</template>

<style scoped>
.history {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
h2 {
  margin: 0;
  font-size: var(--enc-text-section);
}
ol {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
li {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: var(--enc-space-3);
  border-bottom: 1px solid var(--enc-hairline);
  overflow-wrap: anywhere;
}
p {
  margin: 0;
}
.line {
  font-weight: 600;
}
.answers {
  margin: 0;
  padding: 0 0 0 var(--enc-space-4);
  color: var(--enc-ink);
  list-style: disc;
}
.answers li {
  padding: 0;
  border: 0;
}
.when {
  color: var(--enc-ink-secondary);
}
</style>
