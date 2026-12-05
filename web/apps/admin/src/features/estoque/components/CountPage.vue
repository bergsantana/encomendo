<script setup lang="ts">
/**
 * CountPage is Estoque, "Contagem": one row per item de estoque with "Em
 * estoque" (and "Reservado", when some is promised) and the field "Contado". Only the rows with a difference ("+2",
 * "−1") become adjustments, and "Salvar contagem" saves them all or none. A
 * row that moved meanwhile, or was counted under what is reserved, says so
 * and keeps what was typed. It is built at workshop sizes on a phone or tablet: 18 px text, 56 px
 * targets and a 64 px main button (`enc-workshop`, up to 1023 px), the screen
 * of a hand that is counting shelves; a desktop uses the admin sizes. Nothing is worked out beyond the difference shown.
 */
import type { StockItem } from '@encomendo/api'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, nextTick, useTemplateRef, watch } from 'vue'

import { countedValue, difference } from '../count'
import { choicesText, countHint, diffsText, emptyMessage, loadingMessage, noDiffsMessage, noMatchMessage, signedQuantity, wholeNumberMessage } from '../labels'
import SearchBox from './SearchBox.vue'

const props = defineProps<{
  items: readonly StockItem[]
  typed: Readonly<Record<string, string>>
  rowErrors: Readonly<Record<string, string>>
  loaded: boolean
  loading: boolean
  error: string | null
  notice: string | null
  saving: boolean
  /** differenceCount is how many rows will become adjustments. */
  differenceCount: number
}>()

const emit = defineEmits<{
  count: [stockItemId: string, text: string]
  save: []
  retry: []
}>()

const query = defineModel<string>('query', { required: true })
const root = useTemplateRef<HTMLElement>('root')

/** shown narrows the rows by the search, ignoring case and accents; what was typed in a hidden row is kept. */
const shown = computed(() => {
  const needle = fold(query.value)
  return needle === '' ? props.items : props.items.filter((item) => fold(`${item.name} ${choicesText(item.choices)}`).includes(needle))
})

function fold(text: string): string {
  return text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim()
}

function deltaOf(item: StockItem): number | null {
  const delta = difference(item, props.typed[item.id])
  return delta === null || delta === 0 ? null : delta
}

function typedValue(item: StockItem): string {
  return props.typed[item.id] ?? ''
}

function isWrong(item: StockItem): boolean {
  return Number.isNaN(countedValue(props.typed[item.id]))
}

// A refused save or a row that moved: the keyboard goes to the first row to fix.
watch(
  () => props.rowErrors,
  async (errors) => {
    if (Object.keys(errors).length === 0) return
    await nextTick()
    root.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  },
)
</script>

<template>
  <section
    ref="root"
    class="count enc-workshop"
  >
    <p class="hint">
      {{ countHint }}
    </p>

    <SearchBox v-model="query" />

    <p
      v-if="notice"
      role="status"
      class="notice"
    >
      {{ notice }}
    </p>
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

    <ul
      v-if="shown.length > 0"
      class="rows"
      aria-label="Itens em estoque"
    >
      <li
        v-for="item in shown"
        :key="item.id"
        class="row"
      >
        <div class="who">
          <span class="name">{{ item.name }}</span>
          <span
            v-if="item.choices.length > 0"
            class="choices"
          >{{ choicesText(item.choices) }}</span>
        </div>
        <p class="on-hand">
          <span>Em estoque: <span class="enc-number">{{ item.onHand }}</span></span>
          <span
            v-if="item.reserved > 0"
            class="reserved"
          >Reservado: <span class="enc-number">{{ item.reserved }}</span></span>
        </p>
        <BaseInput
          :model-value="typedValue(item)"
          label="Contado"
          inputmode="numeric"
          :aria-label="`Contado: ${item.name} ${choicesText(item.choices)}`.trim()"
          :error="rowErrors[item.id] ?? (isWrong(item) ? wholeNumberMessage : null)"
          @update:model-value="(text) => emit('count', item.id, text)"
        />
        <p
          v-if="deltaOf(item) !== null"
          class="delta enc-number"
        >
          <span class="enc-visually-hidden">Diferença: </span>{{ signedQuantity(deltaOf(item) ?? 0) }}
        </p>
      </li>
    </ul>
    <p
      v-else-if="!loaded && !error"
      class="muted"
    >
      {{ loadingMessage }}
    </p>
    <p
      v-else-if="loaded && !loading"
      class="muted"
    >
      {{ items.length === 0 ? emptyMessage : noMatchMessage }}
    </p>

    <div class="save">
      <BaseButton
        variant="primary"
        :disabled="differenceCount === 0 || saving"
        @click="emit('save')"
      >
        Salvar contagem ({{ diffsText(differenceCount) }})
      </BaseButton>
      <p
        v-if="differenceCount === 0"
        class="muted"
      >
        {{ noDiffsMessage }}
      </p>
    </div>
  </section>
</template>

<style scoped>
.count {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
.muted,
.hint {
  color: var(--enc-ink-secondary);
}
.notice {
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.rows {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(140px, 200px) 64px;
  align-items: start;
  gap: 8px 16px;
  padding: 13px 14px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.name {
  display: block;
  font-weight: 600;
  overflow-wrap: anywhere;
}
.choices {
  display: block;
  color: var(--enc-ink-secondary);
}
.on-hand {
  display: flex;
  flex-direction: column;
  align-self: center;
}
/* What is already promised to orders, so a count under it is understood before the field says so. */
.reserved {
  color: var(--enc-ink-secondary);
}
.delta {
  align-self: center;
  font-weight: 700;
}
.save {
  position: sticky;
  bottom: 0;
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 16px;
  padding: 12px 0;
  background: var(--enc-ground);
}

@media (max-width: 640px) {
  .row {
    grid-template-columns: minmax(0, 1fr);
  }
  .save {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
