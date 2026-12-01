<script setup lang="ts">
/**
 * ActivityEntry is one write of the store: the sentence ("Ana alterou o
 * pedido P-0231"), the time, the area as a tag, and "Ver alterações", which
 * opens one line per field. Every word from the API is shown as text, never
 * as HTML: a label can hold what a client typed on the store page.
 */
import type { AuditEntry } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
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
    <div class="head">
      <p class="sentence">
        {{ entrySentence(entry) }}
      </p>
      <span class="meta">
        <time :datetime="entry.at">{{ formatTime(entry.at, timeZone) }}</time>
        <span class="tag">{{ areaLabels[entry.area] }}</span>
      </span>
    </div>
    <BaseButton
      variant="quiet"
      :aria-expanded="open"
      :aria-controls="changesId"
      @click="open = !open"
    >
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
.entry {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 4px 16px;
  width: 100%;
}
.sentence {
  margin: 0;
  font-weight: 600;
  overflow-wrap: anywhere;
}
.meta {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--enc-ink-secondary);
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
.changes {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 100%;
  margin: 0;
  padding: 8px 0 0;
  border-top: 1px solid var(--enc-hairline);
  list-style: none;
  overflow-wrap: anywhere;
}

/*
 * Phone: two or three lines. The sentence takes the first, then the time, the area and the quiet
 * "Ver alterações" share one; the head's wrapper steps aside so its parts line up with the button.
 */
@media (max-width: 640px) {
  .entry {
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 12px;
  }
  .head {
    display: contents;
  }
  .sentence {
    flex: 0 0 100%;
  }
  .entry > :deep(.enc-button) {
    margin-left: auto;
  }
}
</style>
