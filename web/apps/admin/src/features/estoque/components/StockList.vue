<script setup lang="ts">
/**
 * StockList is the "Itens" table: "Item" (a variation shows its choices under
 * the name), "Em estoque", "Reservado", "Disponível" and "Mínimo", with the
 * badge "Estoque baixo" on an item below its minimum. Roles that change the
 * stock get "Entrada", "Ajustar", "Movimentos", "Estoque mínimo" and "Repor
 * estoque" on each row: "Entrada" stays in view and the other four sit behind
 * "Mais ações", so a row is not a pile of equal buttons; the others get
 * "Movimentos" only. On the phone every row is a compact card (enc-cards--rows).
 */
import type { StockItem } from '@encomendo/api'
import { ActionMenu, BaseButton, IconPlus } from '@encomendo/ui'

import { choicesText } from '../labels'
import LowStockBadge from './LowStockBadge.vue'

defineProps<{
  items: readonly StockItem[]
  canAdjust: boolean
}>()

const emit = defineEmits<{
  entry: [item: StockItem]
  adjust: [item: StockItem]
  movements: [item: StockItem]
  minimum: [item: StockItem]
  restock: [item: StockItem]
}>()
</script>

<template>
  <table class="enc-cards enc-cards--rows">
    <caption class="enc-visually-hidden">
      Itens em estoque
    </caption>
    <thead>
      <tr>
        <th scope="col">
          Item
        </th>
        <th scope="col">
          Em estoque
        </th>
        <th scope="col">
          Reservado
        </th>
        <th scope="col">
          Disponível
        </th>
        <th scope="col">
          Mínimo
        </th>
        <th scope="col">
          <span class="enc-visually-hidden">Ações</span>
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
          <span class="name">{{ item.name }}</span>
          <span
            v-if="item.choices.length > 0"
            class="choices"
          >{{ choicesText(item.choices) }}</span>
          <LowStockBadge v-if="item.low" />
        </th>
        <td
          data-label="Em estoque"
          class="enc-number enc-cards__meta"
        >
          {{ item.onHand }}
        </td>
        <td
          data-label="Reservado"
          class="enc-number enc-cards__meta"
        >
          {{ item.reserved }}
        </td>
        <td
          data-label="Disponível"
          class="enc-number enc-cards__meta"
        >
          {{ item.available }}
        </td>
        <td
          data-label="Mínimo"
          class="enc-number enc-cards__meta"
        >
          {{ item.minQuantity ?? '—' }}
        </td>
        <td class="enc-cards__actions">
          <template v-if="canAdjust">
            <BaseButton
              variant="quiet"
              :aria-label="`Entrada de ${item.name} ${choicesText(item.choices)}`.trim()"
              @click="emit('entry', item)"
            >
              <IconPlus
                :size="18"
                aria-hidden="true"
              />
              Entrada
            </BaseButton>
            <ActionMenu
              class="row-menu"
              label="Mais ações"
              :aria-label="`Mais ações de ${item.name} ${choicesText(item.choices)}`.trim()"
            >
              <BaseButton
                variant="quiet"
                :aria-label="`Ajustar ${item.name} ${choicesText(item.choices)}`.trim()"
                @click="emit('adjust', item)"
              >
                Ajustar
              </BaseButton>
              <BaseButton
                variant="quiet"
                :aria-label="`Movimentos de ${item.name} ${choicesText(item.choices)}`.trim()"
                @click="emit('movements', item)"
              >
                Movimentos
              </BaseButton>
              <BaseButton
                variant="quiet"
                :aria-label="`Estoque mínimo de ${item.name} ${choicesText(item.choices)}`.trim()"
                @click="emit('minimum', item)"
              >
                Estoque mínimo
              </BaseButton>
              <BaseButton
                variant="quiet"
                :aria-label="`Repor estoque de ${item.name} ${choicesText(item.choices)}`.trim()"
                @click="emit('restock', item)"
              >
                Repor estoque
              </BaseButton>
            </ActionMenu>
          </template>
          <BaseButton
            v-else
            variant="quiet"
            :aria-label="`Movimentos de ${item.name} ${choicesText(item.choices)}`.trim()"
            @click="emit('movements', item)"
          >
            Movimentos
          </BaseButton>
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
  vertical-align: top;
}
thead th {
  color: var(--enc-ink-secondary);
}
tbody th {
  font-weight: 400;
}
.name {
  display: block;
  font-weight: 600;
}
.choices {
  display: block;
  color: var(--enc-ink-secondary);
}
tbody th :deep(.low-badge) {
  margin-top: 4px;
}
.enc-cards__actions > .enc-button,
.enc-cards__actions > .row-menu {
  margin: 0 6px 6px 0;
}
@media (max-width: 640px) {
  /*
   * "Entrada" and "Mais ações" share one row; the menu's wrapper steps aside so its panel, once open,
   * takes the full width of the card under both buttons instead of a narrow half.
   */
  .enc-cards__actions > .enc-button {
    margin: 0;
  }
  .enc-cards__actions > .row-menu {
    display: contents;
  }
  .row-menu :deep(.enc-action-menu__button) {
    flex: 1 1 auto;
    width: auto;
  }
  .row-menu :deep(.enc-action-menu__panel) {
    flex: 0 0 100%;
    box-sizing: border-box;
    margin-top: 0;
  }
  .name {
    font-size: 16px;
  }
}
</style>
