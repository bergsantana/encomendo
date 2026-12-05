<script setup lang="ts">
/**
 * ActivityEntry is one write of the store: the sentence ("Ana alterou o
 * pedido P-0231"), the time, the area as a tag, and "Ver alterações", which
 * opens one line per field. Every word from the API is shown as text, never
 * as HTML: a label can hold what a client typed on the store page.
 */
import type { AuditEntry } from '@encomendo/api'
import { BaseButton, IconChevronDown } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { changeText } from '../changes'
import { formatTime } from '../days'
import { areaLabels } from '../areas'
import { entrySentence } from '../sentences'

const props = defineProps<{
  entry: AuditEntry
  /** assembly is the store's word for its last step, which replaces `{Montagem}` in a field's name. */
  assembly: string
  timeZone?: string
}>()

const open = ref(false)
const changesId = useId()
// Money lines keep tabular figures, so amounts line up from one line to the next.
const lines = computed(() =>
  props.entry.changes.map((change) => ({ text: changeText(change, { assembly: props.assembly }, props.timeZone), money: change.kind === 'money' })),
)
</script>

<template>
  <li class="entry">
    <time
      class="time"
      :datetime="entry.at"
    >{{ formatTime(entry.at, timeZone) }}</time>
    <p class="sentence">
      {{ entrySentence(entry) }}
    </p>
    <span class="tag">{{ areaLabels[entry.area] }}</span>
    <BaseButton
      variant="quiet"
      :aria-expanded="open"
      :aria-controls="changesId"
      @click="open = !open"
    >
      <IconChevronDown
        class="chevron"
        :class="{ 'chevron--open': open }"
        :size="16"
        aria-hidden="true"
      />
      Ver alterações
    </BaseButton>
    <ul
      v-if="open"
      :id="changesId"
      class="changes"
    >
      <li
        v-for="(line, index) in lines"
        :key="index"
        :class="{ 'enc-number': line.money }"
      >
        {{ line.text }}
      </li>
    </ul>
  </li>
</template>

<style scoped>
/*
 * One row of the day's sheet: when, what happened, the area, and the quiet button that opens the field changes
 * under the sentence. The DOM order is the reading order (time, sentence, area, button, changes).
 */
.entry {
  display: grid;
  grid-template-columns: max-content minmax(0, 1fr) auto auto;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
  padding: var(--enc-space-3) 0;
  border-top: 1px solid var(--enc-hairline);
}
.entry:first-child {
  border-top: 0;
  padding-top: 0;
}
.entry:last-child {
  padding-bottom: 0;
}
.time {
  color: var(--enc-ink-secondary);
  font-variant-numeric: tabular-nums;
}
.sentence {
  margin: 0;
  font-weight: 600;
  overflow-wrap: anywhere;
}
.tag {
  padding: 1px 8px;
  border-radius: var(--enc-radius-badge);
  border: 1px solid var(--enc-hairline);
  background: var(--enc-ground);
  color: var(--enc-ink-secondary);
  font-size: 12px;
  font-weight: 600;
}
.chevron {
  transition: transform var(--enc-duration) var(--enc-ease);
}
.chevron--open {
  transform: rotate(180deg);
}
.changes {
  display: flex;
  flex-direction: column;
  grid-column: 2 / -1;
  gap: var(--enc-space-1);
  margin: 0;
  padding: var(--enc-space-2) 0 0;
  border-top: 1px solid var(--enc-hairline);
  list-style: none;
  overflow-wrap: anywhere;
}

/* Phone: the sentence takes the line after the time, then the area and the quiet button share the next one. */
@media (max-width: 640px) {
  .entry {
    grid-template-columns: auto minmax(0, 1fr) auto;
  }
  .sentence {
    grid-column: 2 / -1;
  }
  .tag {
    grid-column: 2;
    justify-self: start;
  }
  .changes {
    grid-column: 1 / -1;
  }
}
</style>
