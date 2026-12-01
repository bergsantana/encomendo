<script setup lang="ts">
/**
 * ItemsTable is "Itens": item, "Origem" (with the supplier when the API
 * sends one), "Situação" (the item's word and color), "Previsto" and the
 * actions. "Custo" shows only when the API sent a cost, which is only for
 * the owner. A bought item also shows what purchasing knows of it under its
 * situation: its pedido de compra ("C-0012", a link for the roles that buy)
 * and "Prazo do fornecedor {data}"; its actions are "Ver em Compras" while it
 * is "A comprar" and "Receber itens" once it was sent, for the roles that
 * receive. A stock item the stock could not give shows the badge "Sem estoque"
 * with why, and a reserved one offers "Com defeito" to `order:manage`. With
 * Produção on, an in-house item shows its stage and responsável from the
 * board's job, and "Ver em Produção"; the board moves it, so its move buttons
 * are only what the API still allows. On the phone each item is a card.
 * Everything shown is the API's.
 */
import type { OrderPurchase, ProductionJobState } from '@encomendo/api'
import { BaseButton, PageSection, StatusBadge } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import { formatCivilDate, formatMoney } from '../../../format'
import { type ItemCheck, type ItemStatus, itemStatusLabel, itemTone, jobLabel, type OrderItem, outOfStockHint, outOfStockLabel, sourcingLabel } from '../labels'
import ItemMoveMenu from './ItemMoveMenu.vue'

const props = defineProps<{
  items: readonly OrderItem[]
  /** canMove is `order:write` on an order that is still open. */
  canMove: boolean
  busy: boolean
  /** purchases is what purchasing knows of the bought items, by order item. */
  purchases: Readonly<Record<string, OrderPurchase>>
  /** canBuy is `purchase:write`: the C-number opens its pedido de compra and "Ver em Compras" is offered. */
  canBuy: boolean
  /** canReceive is `receiving:write`: "Receber itens" is offered. */
  canReceive: boolean
  /** canDefect is `order:manage`: "Com defeito" is offered on a reserved item. */
  canDefect: boolean
  /** production is whether the store uses Produção própria. */
  production: boolean
  /** jobs are the board's jobs of the in-house items, by order item: their stage and responsável. */
  jobs: Readonly<Record<string, ProductionJobState>>
}>()

const emit = defineEmits<{
  move: [itemId: string, to: ItemStatus, check?: ItemCheck]
  defect: [itemId: string]
}>()

const showCost = computed(() => props.items.some((item) => item.cost !== undefined))

type PurchaseLineOf = Extract<OrderPurchase, { lineId: string }>

/** lines holds, by item, the purchase line of the items that have one: sent, received or defective, never the "A comprar" state. */
const lines = computed(() => {
  const found: Record<string, PurchaseLineOf> = {}
  for (const [itemId, purchase] of Object.entries(props.purchases)) if ('lineId' in purchase) found[itemId] = purchase
  return found
})

/** isBought is true for the items that go through Compras: everything but what the store makes. */
function isBought(item: OrderItem): boolean {
  return item.sourcingMode !== 'in_house'
}

const sentStatuses: readonly ItemStatus[] = ['sent_to_supplier', 'in_transit']

/** situation is the word of an item's "Situação": with Produção on, an in-house item's stage (Na fila, the stage's name, Pronto) until it is installed. */
function situation(item: OrderItem): string {
  const job = props.jobs[item.id]
  if (props.production && item.sourcingMode === 'in_house' && job !== undefined && item.status !== 'installed') return jobLabel(job)
  return itemStatusLabel(item.status, item.sourcingMode)
}
</script>

<template>
  <PageSection
    class="items"
    title="Itens"
    aria-label="Itens"
  >
    <table class="enc-cards enc-cards--rows">
      <caption class="enc-visually-hidden">
        Itens do pedido
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Item
          </th>
          <th scope="col">
            Origem
          </th>
          <th scope="col">
            Situação
          </th>
          <th scope="col">
            Previsto
          </th>
          <th
            v-if="showCost"
            scope="col"
            class="number"
          >
            Custo
          </th>
          <th scope="col">
            Ações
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
              v-if="item.quantity > 1"
              class="muted"
            > × {{ item.quantity }}</span>
            <span
              v-for="chosen in item.options"
              :key="chosen.optionId"
              class="muted option"
            >{{ chosen.name }}: {{ chosen.label }}</span>
          </th>
          <td
            class="enc-cards__meta"
            data-label="Origem"
          >
            {{ sourcingLabel(item.sourcingMode) }}
            <span
              v-if="item.supplier"
              class="muted supplier"
            >{{ item.supplier.name }}</span>
          </td>
          <td
            class="situation enc-cards__line"
            data-label="Situação"
          >
            <StatusBadge
              :label="situation(item)"
              :phase="itemTone(item.status)"
            />
            <template v-if="item.stockState === 'out_of_stock' && item.sourcingMode === 'stock'">
              <StatusBadge
                class="stock-badge"
                :label="outOfStockLabel"
                phase="sourcing"
              />
              <span class="muted purchase">{{ outOfStockHint }}</span>
            </template>
            <span
              v-if="production && item.status !== 'installed' && jobs[item.id]?.assignee"
              class="muted purchase"
            >Responsável: {{ jobs[item.id]?.assignee?.name }}</span>
            <template v-if="isBought(item) && lines[item.id]">
              <span
                v-if="lines[item.id]?.number"
                class="muted purchase"
              >
                <RouterLink
                  v-if="canBuy && lines[item.id]?.supplierOrderId"
                  class="enc-code"
                  :to="{ name: 'supplier-order', params: { supplierOrderId: lines[item.id]?.supplierOrderId ?? '' } }"
                >{{ lines[item.id]?.number }}</RouterLink>
                <span
                  v-else
                  class="enc-code"
                >{{ lines[item.id]?.number }}</span>
              </span>
              <span
                v-if="lines[item.id]?.promisedDate"
                class="muted purchase"
              >Prazo do fornecedor {{ formatCivilDate(lines[item.id]?.promisedDate ?? '') }}</span>
            </template>
          </td>
          <td
            class="enc-number enc-cards__meta"
            data-label="Previsto"
          >
            {{ item.arrivedOn !== null ? `Recebido em ${formatCivilDate(item.arrivedOn)}` : formatCivilDate(item.expectedDate) }}
          </td>
          <td
            v-if="showCost"
            class="number enc-number enc-cards__meta"
            data-label="Custo"
          >
            {{ item.cost ? formatMoney(item.cost.cents, item.cost.currency) : '—' }}
          </td>
          <td
            class="enc-cards__actions"
            data-label="Ações"
          >
            <RouterLink
              v-if="isBought(item) && item.status === 'to_buy' && canBuy"
              class="link-button"
              :to="{ name: 'purchasing' }"
              :aria-label="`Ver em Compras: ${item.name}`"
            >
              Ver em Compras
            </RouterLink>
            <RouterLink
              v-if="isBought(item) && sentStatuses.includes(item.status) && canReceive"
              class="link-button"
              :to="{ name: 'receive', query: lines[item.id]?.supplierOrderId ? { pedido: lines[item.id]?.supplierOrderId } : {} }"
              :aria-label="`Receber itens: ${item.name}`"
            >
              Receber itens
            </RouterLink>
            <RouterLink
              v-if="production && item.sourcingMode === 'in_house' && item.status !== 'installed'"
              class="link-button"
              :to="{ name: 'production' }"
              :aria-label="`Ver em Produção: ${item.name}`"
            >
              Ver em Produção
            </RouterLink>
            <BaseButton
              v-if="canDefect && item.status === 'reserved'"
              :disabled="busy"
              :aria-label="`Com defeito: ${item.name}`"
              @click="emit('defect', item.id)"
            >
              Com defeito
            </BaseButton>
            <ItemMoveMenu
              v-if="canMove"
              :item="item"
              :busy="busy"
              @move="(to, check) => emit('move', item.id, to, check)"
            />
          </td>
        </tr>
      </tbody>
    </table>
  </PageSection>
</template>

<style scoped>
.items {
  width: 100%;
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
  vertical-align: top;
}
thead th {
  color: var(--enc-ink-secondary);
}
tbody th {
  font-weight: 400;
}
.name {
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.option,
.supplier,
.purchase {
  display: block;
}
.stock-badge {
  margin-left: 4px;
}
.link-button {
  display: inline-flex;
  align-items: center;
  box-sizing: border-box;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.number {
  text-align: right;
}

/*
 * Phone: compact cards (enc-cards--rows, tokens.css). The item's name is the
 * title, "Situação" is a line whose badge, pedido de compra and prazo share
 * a row, "Origem", "Previsto" and "Custo" are inline, the buttons end the card.
 */
@media (max-width: 640px) {
  .number {
    text-align: left;
  }
  table.enc-cards--rows tbody td.situation {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
  }
  .stock-badge {
    margin-left: 0;
  }
  .situation .purchase {
    display: inline;
  }
  table.enc-cards--rows tbody td.enc-cards__actions:empty {
    display: none;
  }
}
</style>
