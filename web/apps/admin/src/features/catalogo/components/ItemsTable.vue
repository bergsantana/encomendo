<script setup lang="ts">
/**
 * ItemsTable is the Itens table. "Custo" and "Margem" are columns only when
 * the API sent them on a row, which it does for the owner alone (ADR 0025);
 * the screen never decides that from the role. Prices, margins and days are
 * shown as the API computed them.
 */
import type { Category, ItemSummary } from '@encomendo/api'
import { computed } from 'vue'

import { formatDays, formatMargin, formatMoney, formatPrice } from '../../../format'
import { sourcingLabel } from '../labels'
import ArchivedMark from './ArchivedMark.vue'
import PublishedSwitch from './PublishedSwitch.vue'

const props = defineProps<{
  items: readonly ItemSummary[]
  categories: readonly Category[]
  /** canWrite lets the "No portal" switch change; without it the switch only shows. */
  canWrite: boolean
  /** publishingId is the row whose "No portal" is being saved; its switch waits. */
  publishingId: string | null
}>()

const emit = defineEmits<{
  edit: [item: ItemSummary]
  publish: [item: ItemSummary, published: boolean]
}>()

const showCosts = computed(() => props.items.some((item) => item.cost !== undefined || item.margin !== undefined))
const categoryNames = computed(() => new Map(props.categories.map((category) => [category.id, category.name])))

function categoryName(item: ItemSummary): string {
  return item.categoryId === null ? 'Sem categoria' : (categoryNames.value.get(item.categoryId) ?? 'Sem categoria')
}

function cost(item: ItemSummary): string {
  return item.cost === null || item.cost === undefined ? '—' : formatMoney(item.cost.cents, item.cost.currency)
}

function margin(item: ItemSummary): string {
  // An item on request has no price, so the API sends no margin for it (ADR 0037).
  if (item.margin === null || item.margin === undefined || item.price === undefined) return '—'
  return formatMargin(item.margin, item.price.currency)
}
</script>

<template>
  <table class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked">
    <caption class="enc-visually-hidden">
      Itens do catálogo
    </caption>
    <thead>
      <tr>
        <th scope="col">
          Item
        </th>
        <th scope="col">
          Categoria
        </th>
        <th scope="col">
          Origem
        </th>
        <th scope="col">
          Fornecedor
        </th>
        <th scope="col">
          Prazo
        </th>
        <th
          v-if="showCosts"
          scope="col"
          class="number"
        >
          Custo
        </th>
        <th
          scope="col"
          class="number"
        >
          Preço
        </th>
        <th
          v-if="showCosts"
          scope="col"
          class="number"
        >
          Margem
        </th>
        <th scope="col">
          No portal
        </th>
      </tr>
    </thead>
    <tbody>
      <tr
        v-for="item in items"
        :key="item.id"
      >
        <th
          scope="row"
          class="enc-cards__title"
        >
          <button
            type="button"
            class="name enc-row-link"
            @click="emit('edit', item)"
          >
            {{ item.name }}
          </button>
          <ArchivedMark v-if="item.archived" />
        </th>
        <td
          class="enc-cards__meta"
          data-label="Categoria"
        >
          {{ categoryName(item) }}
        </td>
        <td
          class="enc-cards__meta"
          data-label="Origem"
        >
          {{ sourcingLabel(item.sourcingMode) }}
        </td>
        <td
          class="enc-cards__meta"
          data-label="Fornecedor"
        >
          {{ item.mainSupplierName ?? '—' }}
        </td>
        <td
          class="enc-cards__meta"
          data-label="Prazo"
        >
          {{ formatDays(item.readyDays) }}
        </td>
        <td
          v-if="showCosts"
          class="number enc-number enc-cards__meta"
          data-label="Custo"
        >
          {{ cost(item) }}
        </td>
        <td
          class="number enc-number enc-cards__meta"
          data-label="Preço"
        >
          {{ formatPrice(item.price) }}
        </td>
        <td
          v-if="showCosts"
          class="number enc-number enc-cards__meta"
          data-label="Margem"
        >
          {{ margin(item) }}
        </td>
        <td
          class="published enc-cards__aside"
          data-label="No portal"
        >
          <PublishedSwitch
            :checked="item.published"
            :label="`Mostrar ${item.name} na página da loja`"
            :disabled="!canWrite || item.archived"
            :busy="publishingId === item.id"
            @toggle="(published) => emit('publish', item, published)"
          />
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
table {
  width: 100%;
  border-collapse: collapse;
  font-family: var(--enc-font-condensed);
  font-size: var(--enc-table-size, 13px);
}
th,
td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
}
thead th {
  color: var(--enc-ink-secondary);
}
tbody th {
  font-weight: 400;
}
.number {
  text-align: right;
}
.name {
  padding: 0;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  text-decoration: underline;
  cursor: pointer;
}

/*
 * Phone: the compact rows of enc-cards--rows (tokens.css). The name is the title and "No portal" sits
 * beside it, with its caption shown (tokens.css hides an aside's caption, which suits a badge but not a
 * switch); the other fields run inline under them and wrap as needed.
 */
@media (max-width: 640px) {
  .number {
    text-align: left;
  }
  .name {
    min-height: var(--enc-control-height);
    text-align: left;
  }
  table.enc-cards--rows tbody td.enc-cards__aside.published {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  table.enc-cards--rows tbody td.enc-cards__aside.published[data-label]::before {
    position: static;
    display: inline;
    width: auto;
    height: auto;
    overflow: visible;
    clip-path: none;
    color: var(--enc-ink-secondary);
    font-size: 12px;
    white-space: nowrap;
  }
}
</style>
