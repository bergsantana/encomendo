<script setup lang="ts">
/**
 * ItemsTab is Estoque, "Itens": the search "Buscar item", the filter "Todos" /
 * "Estoque baixo", "Entrada" for the roles that change the stock, "Revise o
 * estoque" above the table for items whose catalog item changed under them,
 * and the table itself. The API decides what is low and what needs a review.
 */
import type { StockItem, StockReview } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { emptyMessage, loadingMessage, noMatchMessage, reviewText, stockName } from '../labels'
import type { StockFilter } from '../store'
import SearchBox from './SearchBox.vue'
import StockList from './StockList.vue'

const props = defineProps<{
  items: readonly StockItem[]
  review: readonly StockReview[]
  loaded: boolean
  loading: boolean
  error: string | null
  query: string
  filter: StockFilter
  canAdjust: boolean
}>()

const emit = defineEmits<{
  search: [text: string]
  filter: [filter: StockFilter]
  entry: [item: StockItem | null]
  adjust: [item: StockItem]
  movements: [item: StockItem]
  minimum: [item: StockItem]
  restock: [item: StockItem]
  retry: []
}>()

const group = useId()
const text = ref(props.query)
const choices = [
  { value: 'all', label: 'Todos' },
  { value: 'low', label: 'Estoque baixo' },
] as const

/** filtered is a search or the low filter being on, so an empty list means "nothing found" rather than "nothing yet". */
const filtered = computed(() => props.query.trim() !== '' || props.filter === 'low')
</script>

<template>
  <div class="tab">
    <div class="toolbar">
      <SearchBox
        v-model="text"
        :delay="300"
        @search="emit('search', $event)"
      />
      <fieldset class="filter">
        <legend class="enc-visually-hidden">
          Filtrar o estoque
        </legend>
        <label
          v-for="choice in choices"
          :key="choice.value"
          class="enc-check"
        >
          <input
            type="radio"
            :name="group"
            :value="choice.value"
            :checked="filter === choice.value"
            @change="emit('filter', choice.value)"
          >
          {{ choice.label }}
        </label>
      </fieldset>
      <BaseButton
        v-if="canAdjust"
        variant="primary"
        @click="emit('entry', null)"
      >
        Entrada
      </BaseButton>
    </div>

    <section
      v-if="review.length > 0"
      class="review"
      aria-labelledby="review-title"
    >
      <h2 id="review-title">
        Revise o estoque
      </h2>
      <ul>
        <li
          v-for="entry in review"
          :key="entry.stockItem.id"
        >
          <span>{{ reviewText(entry) }}</span>
          <BaseButton
            v-if="canAdjust"
            :aria-label="`Ajustar ${stockName(entry.stockItem)}`"
            @click="emit('adjust', entry.stockItem)"
          >
            Ajustar
          </BaseButton>
        </li>
      </ul>
    </section>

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

    <StockList
      v-if="items.length > 0"
      :items="items"
      :can-adjust="canAdjust"
      @entry="emit('entry', $event)"
      @adjust="emit('adjust', $event)"
      @movements="emit('movements', $event)"
      @minimum="emit('minimum', $event)"
      @restock="emit('restock', $event)"
    />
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
      {{ filtered ? noMatchMessage : emptyMessage }}
    </p>
  </div>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 16px;
  width: 100%;
}
p,
h2 {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px 16px;
}
.filter {
  display: flex;
  gap: 16px;
  margin: 0;
  padding: 0;
  border: 0;
}
.review {
  align-self: stretch;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.review h2 {
  font-size: 15px;
}
.review ul {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 8px 0 0;
  padding: 0;
  list-style: none;
}
.review li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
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

@media (max-width: 640px) {
  .toolbar {
    flex-direction: column;
    align-items: stretch;
    align-self: stretch;
  }
  .toolbar > :deep(.search) {
    align-items: stretch;
  }
}
</style>
