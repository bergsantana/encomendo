<script setup lang="ts">
/**
 * StockList is the "Itens" table: "Item" (a variation shows its choices under
 * the name), "Em estoque", "Reservado", "Disponível" and "Mínimo", with the
 * badge "Estoque baixo" on an item below its minimum. The three quantities
 * stand side by side, each named, so what is on the shelf, what is promised
 * and what is left read as one fact (admin v2). Roles that change the stock
 * get "Entrada" and "Movimentos" (the item's history) beside the item, and
 * "Ajustar", "Estoque mínimo" and "Repor estoque" behind "Mais ações", so a
 * row is not a pile of equal buttons; the others get "Movimentos" only. On
 * the phone every row is a compact card (enc-cards--rows).
 */
import type { StockItem } from '@encomendo/api'
import { ActionMenu, BaseButton, IconPlus } from '@encomendo/ui'

import ListSheet from '../../../components/ListSheet.vue'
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

/** itemName is the item's name with its choices, so a button's accessible name tells two variations apart. */
function itemName(item: StockItem): string {
  return `${item.name} ${choicesText(item.choices)}`.trim()
}
</script>

<template>
  <ListSheet>
    <table class="enc-cards enc-cards--rows">
      <caption class="enc-visually-hidden">
        Itens em estoque
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Item
          </th>
          <th
            scope="col"
            class="num"
          >
            Em estoque
          </th>
          <th
            scope="col"
            class="num"
          >
            Reservado
          </th>
          <th
            scope="col"
            class="num"
          >
            Disponível
          </th>
          <th
            scope="col"
            class="num"
          >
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
            class="enc-number enc-cards__meta num"
          >
            {{ item.onHand }}
          </td>
          <td
            data-label="Reservado"
            class="enc-number enc-cards__meta num"
          >
            {{ item.reserved }}
          </td>
          <td
            data-label="Disponível"
            class="enc-number enc-cards__meta num"
          >
            {{ item.available }}
          </td>
          <td
            data-label="Mínimo"
            class="enc-number enc-cards__meta num"
          >
            {{ item.minQuantity ?? '—' }}
          </td>
          <td class="enc-cards__actions">
            <template v-if="canAdjust">
              <BaseButton
                variant="quiet"
                :aria-label="`Entrada de ${itemName(item)}`"
                @click="emit('entry', item)"
              >
                <IconPlus
                  :size="18"
                  aria-hidden="true"
                />
                Entrada
              </BaseButton>
              <BaseButton
                variant="quiet"
                :aria-label="`Movimentos de ${itemName(item)}`"
                @click="emit('movements', item)"
              >
                Movimentos
              </BaseButton>
              <ActionMenu
                class="row-menu"
                label="Mais ações"
                :aria-label="`Mais ações de ${itemName(item)}`"
              >
                <BaseButton
                  variant="quiet"
                  :aria-label="`Ajustar ${itemName(item)}`"
                  @click="emit('adjust', item)"
                >
                  Ajustar
                </BaseButton>
                <BaseButton
                  variant="quiet"
                  :aria-label="`Estoque mínimo de ${itemName(item)}`"
                  @click="emit('minimum', item)"
                >
                  Estoque mínimo
                </BaseButton>
                <BaseButton
                  variant="quiet"
                  :aria-label="`Repor estoque de ${itemName(item)}`"
                  @click="emit('restock', item)"
                >
                  Repor estoque
                </BaseButton>
              </ActionMenu>
            </template>
            <BaseButton
              v-else
              variant="quiet"
              :aria-label="`Movimentos de ${itemName(item)}`"
              @click="emit('movements', item)"
            >
              Movimentos
            </BaseButton>
          </td>
        </tr>
      </tbody>
    </table>
  </ListSheet>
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
  padding: 11px 12px;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
  vertical-align: top;
}
thead th {
  color: var(--enc-ink-secondary);
  font-size: 12px;
  font-weight: 600;
}
/* Quantities line up on their right edge, so a column of them is scanned by size. */
.num {
  text-align: right;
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
   * "Entrada", "Movimentos" and "Mais ações" share the row; the menu's wrapper steps aside so its panel,
   * once open, takes the full width of the card under the buttons instead of a narrow half.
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
