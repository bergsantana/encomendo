<script setup lang="ts">
/**
 * ProductionBoard is "Quadro": the columns "Na fila", one per stage and
 * "Pronto", each with its count and its cards. On a desktop all the columns
 * sit side by side; on the phone (640 px and narrower) one column shows at a
 * time and the columns are tabs. CSS decides which; the script only keeps the
 * chosen tab. It draws what the API sent and passes every card action up.
 */
import type { ProductionBoard, ProductionJob } from '@encomendo/api'
import { computed, ref, useId, useTemplateRef } from 'vue'

import { type Column, columnsOf, planOf } from '../board'
import { emptyColumnMessage, queueHint } from '../labels'
import JobCard from './JobCard.vue'

const props = defineProps<{
  board: ProductionBoard
  canWrite: boolean
  canAssign: boolean
  myId: string | null
  busy: readonly string[]
}>()

const emit = defineEmits<{
  start: [job: ProductionJob]
  next: [job: ProductionJob]
  previous: [job: ProductionJob]
  ok: [job: ProductionJob]
  defect: [job: ProductionJob]
  choose: [job: ProductionJob]
  unassign: [job: ProductionJob]
  take: [job: ProductionJob]
  drop: [job: ProductionJob]
}>()

const scope = useId()
const strip = useTemplateRef<HTMLElement>('strip')
const columns = computed(() => columnsOf(props.board))
const chosen = ref('queued')
/** selected is the column the phone shows; a column that is gone (a stage removed) falls back to the first. */
const selected = computed(() => columns.value.find((column) => column.id === chosen.value)?.id ?? 'queued')

function tabId(column: Column): string {
  return `${scope}-tab-${column.id}`
}

function columnId(column: Column): string {
  return `${scope}-column-${column.id}`
}

/** onKeydown moves between the tabs with the arrow keys, Home and End, selecting the one it lands on. */
function onKeydown(event: KeyboardEvent, index: number): void {
  const count = columns.value.length
  const target = { ArrowRight: (index + 1) % count, ArrowLeft: (index - 1 + count) % count, Home: 0, End: count - 1 }[event.key]
  const column = target === undefined ? undefined : columns.value[target]
  if (target === undefined || column === undefined) return
  event.preventDefault()
  chosen.value = column.id
  const tab = strip.value?.children[target]
  if (tab instanceof HTMLElement) tab.focus()
}
</script>

<template>
  <div class="board">
    <div
      ref="strip"
      class="column-tabs"
      role="tablist"
      aria-label="Colunas do quadro"
    >
      <button
        v-for="(column, index) in columns"
        :id="tabId(column)"
        :key="column.id"
        type="button"
        role="tab"
        :aria-selected="selected === column.id"
        :aria-controls="columnId(column)"
        :tabindex="selected === column.id ? 0 : -1"
        @click="chosen = column.id"
        @keydown="(event) => onKeydown(event, index)"
      >
        {{ column.title }}
        <span class="count enc-number">{{ column.jobs.length }}</span>
      </button>
    </div>

    <div class="columns">
      <section
        v-for="column in columns"
        :id="columnId(column)"
        :key="column.id"
        class="column"
        role="tabpanel"
        :data-selected="selected === column.id"
        :aria-labelledby="tabId(column)"
      >
        <h2 :id="`${columnId(column)}-title`">
          {{ column.title }}
          <span class="count enc-number">{{ column.jobs.length }}</span>
        </h2>
        <p
          v-if="column.kind === 'queued'"
          class="muted"
        >
          {{ queueHint }}
        </p>
        <JobCard
          v-for="job in column.jobs"
          :key="job.orderItemId"
          :job="job"
          :plan="planOf(job, board.stages)"
          :can-write="canWrite"
          :can-assign="canAssign"
          :my-id="myId"
          :busy="busy.includes(job.orderItemId)"
          @start="emit('start', job)"
          @next="emit('next', job)"
          @previous="emit('previous', job)"
          @ok="emit('ok', job)"
          @defect="emit('defect', job)"
          @choose="emit('choose', job)"
          @unassign="emit('unassign', job)"
          @take="emit('take', job)"
          @drop="emit('drop', job)"
        />
        <p
          v-if="column.jobs.length === 0"
          class="muted"
        >
          {{ emptyColumnMessage }}
        </p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.board {
  min-width: 0;
  width: 100%;
}
/* The tabs are for the phone only; a desktop shows every column. */
.column-tabs {
  display: none;
}
.columns {
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: minmax(250px, 1fr);
  align-items: start;
  gap: var(--enc-space-4);
  overflow-x: auto;
  padding-bottom: var(--enc-space-2);
}
/* The columns stand on the ground and the job cards are the sheets (admin v2), so no sheet holds another. */
.column {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
}
h2 {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--enc-space-2);
  margin: 0 0 var(--enc-space-1);
  padding-bottom: var(--enc-space-2);
  border-bottom: 1px solid var(--enc-hairline);
  font-size: 1em;
  font-weight: 600;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.count {
  padding: 0 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-surface);
  border: 1px solid var(--enc-hairline);
}

/*
 * Desktop: the board scrolls sideways when the columns do not fit, so the
 * right edge fades while there is more to the right and the fade is gone at
 * the end of the scroll (a scroll-driven animation, no script). The column
 * widths are untouched. Browsers without scroll timelines keep a slim,
 * always-visible scrollbar as the cue.
 */
@property --board-fade {
  syntax: '<length>';
  inherits: false;
  initial-value: 0px;
}
@keyframes board-fade-out {
  0%,
  90% {
    --board-fade: 48px;
  }
  100% {
    --board-fade: 0px;
  }
}
@media (min-width: 1024px) {
  .columns {
    scrollbar-width: thin;
    scrollbar-color: var(--enc-ink-secondary) var(--enc-hairline);
  }
  @supports (animation-timeline: scroll()) {
    .columns {
      mask-image: linear-gradient(to right, #000 calc(100% - var(--board-fade)), transparent);
      animation: board-fade-out linear both;
      animation-timeline: scroll(self inline);
    }
  }
}

@media (max-width: 640px) {
  .column-tabs {
    display: flex;
    gap: 4px;
    margin-bottom: 12px;
    border-bottom: 1px solid var(--enc-hairline);
    overflow-x: auto;
  }
  .column-tabs [role='tab'] {
    display: flex;
    flex: 0 0 auto;
    align-items: center;
    gap: 6px;
    min-height: var(--enc-control-height);
    padding: 0 12px;
    border: 0;
    background: none;
    color: var(--enc-ink);
    font: inherit;
    white-space: nowrap;
    cursor: pointer;
  }
  .column-tabs [role='tab'][aria-selected='true'] {
    box-shadow: inset 0 -3px 0 var(--enc-accent);
    font-weight: 600;
  }
  .columns {
    display: block;
    overflow: visible;
  }
  .column:not([data-selected='true']) {
    display: none;
  }
  /* The tab already names and counts the column. */
  .column h2 {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}
</style>
