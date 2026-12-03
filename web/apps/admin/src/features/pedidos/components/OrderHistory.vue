<script setup lang="ts">
/**
 * OrderHistory is "Histórico": what happened to the order, newest first, as
 * "{quem} {o quê}" with its date and time ("Ana moveu para Em montagem"). It
 * starts closed behind its own title, which is the button that opens it: the
 * screen is about what to do next, and the log is for when someone asks.
 */
import type { HistoryEntry, Order } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { ref, useId } from 'vue'

import type { OnlinePayment } from '../charges'
import { historyText } from '../historyText'

withDefaults(
  defineProps<{
    entries: readonly HistoryEntry[]
    items: Order['items']
    timeZone?: string
    loading: boolean
    error: string | null
    hasMore: boolean
    /** online tells which payments Asaas made, so their entries say "Asaas" and the installments (the API's history entry has no flag for it). */
    online?: ReadonlyMap<string, OnlinePayment>
  }>(),
  { timeZone: undefined, online: () => new Map() },
)

const emit = defineEmits<{
  more: []
}>()

const expanded = ref(false)
const bodyId = useId()

function when(instant: string, timeZone: string | undefined): string {
  return new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short', timeZone }).format(new Date(instant))
}
</script>

<template>
  <section
    class="history"
    aria-label="Histórico"
  >
    <!-- The heading holds the button, so the title keeps its place in the page outline. -->
    <h2 class="title">
      <button
        type="button"
        class="toggle"
        :aria-expanded="expanded"
        :aria-controls="bodyId"
        @click="expanded = !expanded"
      >
        Histórico
      </button>
    </h2>
    <div
      v-if="expanded"
      :id="bodyId"
      class="body"
    >
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <ol v-if="entries.length > 0">
        <li
          v-for="(entry, index) in entries"
          :key="`${entry.at}-${index}`"
        >
          <span>{{ historyText(entry, items, online) }}</span>
          <time
            class="muted"
            :datetime="entry.at"
          >{{ when(entry.at, timeZone) }}</time>
        </li>
      </ol>
      <p
        v-else-if="loading"
        class="muted"
      >
        Carregando o histórico…
      </p>
      <BaseButton
        v-if="hasMore"
        :disabled="loading"
        @click="emit('more')"
      >
        Carregar mais
      </BaseButton>
    </div>
  </section>
</template>

<style scoped>
.history {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
}
.title {
  margin: 0;
  font-size: var(--enc-text-section, 16px);
  font-weight: 600;
}
/* The title is a disclosure button that looks like the other section titles, with a chevron to say it opens. */
.toggle {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-2);
  min-height: var(--enc-control-height, 32px);
  padding: 0 var(--enc-space-2);
  margin-left: calc(var(--enc-space-2) * -1);
  border: 1px solid transparent;
  border-radius: var(--enc-radius-card);
  background: transparent;
  color: var(--enc-ink);
  font: inherit;
  cursor: pointer;
  transition: background-color var(--enc-duration, 120ms) var(--enc-ease, ease-out);
}
.toggle::after {
  content: '';
  width: 6px;
  height: 6px;
  border-right: 2px solid currentcolor;
  border-bottom: 2px solid currentcolor;
  transform: rotate(45deg) translateY(-2px);
}
.toggle[aria-expanded='true']::after {
  transform: rotate(-135deg);
}
.toggle:hover {
  background: var(--enc-hover);
}
.body {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
ol {
  display: flex;
  flex-direction: column;
  width: 100%;
  margin: 0;
  padding: 0;
  list-style: none;
}
li {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 2px var(--enc-space-4);
  padding: var(--enc-space-2) 0;
  border-bottom: 1px solid var(--enc-hairline);
}
.muted {
  color: var(--enc-ink-secondary);
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

@media (max-width: 640px) {
  .body {
    align-items: stretch;
  }
  li {
    flex-direction: column;
  }
}
</style>
