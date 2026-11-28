<script setup lang="ts">
/**
 * MovementsSheet is "Movimentos de {item}": every entry, receipt, adjustment,
 * use and write-off of one item de estoque, newest first, with "Carregar
 * mais". Every role reads it. On the phone each movement is a card.
 */
import type { StockItem, StockMovement } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'

import { formatDate } from '../../../format'
import { movementName, noMovementsMessage, signedQuantity, stockName } from '../labels'

defineProps<{
  item: StockItem
  movements: readonly StockMovement[]
  loaded: boolean
  loading: boolean
  error: string | null
  hasMore: boolean
  /** timeZone is the store's, so "Data" shows the day the store lived it. */
  timeZone?: string
}>()

const emit = defineEmits<{
  loadMore: []
  retry: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    :title="`Movimentos de ${stockName(item)}`"
    variant="drawer"
    @close="emit('close')"
  >
    <div class="sheet">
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

      <table
        v-if="movements.length > 0"
        class="enc-cards"
      >
        <caption class="enc-visually-hidden">
          Movimentos
        </caption>
        <thead>
          <tr>
            <th scope="col">
              Data
            </th>
            <th scope="col">
              Movimento
            </th>
            <th scope="col">
              Quantidade
            </th>
            <th scope="col">
              Por
            </th>
            <th scope="col">
              Referência
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="movement in movements"
            :key="movement.id"
          >
            <td data-label="Data">
              {{ formatDate(movement.at, timeZone) }}
            </td>
            <td data-label="Movimento">
              {{ movementName(movement) }}
              <span
                v-if="movement.note"
                class="note"
              >{{ movement.note }}</span>
            </td>
            <td
              data-label="Quantidade"
              class="enc-number"
            >
              {{ signedQuantity(movement.quantity) }}
            </td>
            <td data-label="Por">
              {{ movement.by?.name ?? 'Sistema' }}
            </td>
            <td data-label="Referência">
              {{ movement.ref ?? '—' }}
            </td>
          </tr>
        </tbody>
      </table>
      <p
        v-else-if="!loaded && !error"
        class="muted"
      >
        Carregando os movimentos…
      </p>
      <p
        v-else-if="loaded"
        class="muted"
      >
        {{ noMovementsMessage }}
      </p>

      <BaseButton
        v-if="hasMore"
        :disabled="loading"
        @click="emit('loadMore')"
      >
        Carregar mais
      </BaseButton>

      <div class="buttons enc-sheet-actions">
        <BaseButton @click="emit('close')">
          Fechar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.sheet {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 16px;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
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
.note {
  display: block;
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-self: stretch;
}
</style>
