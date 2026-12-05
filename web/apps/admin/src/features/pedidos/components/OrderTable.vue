<script setup lang="ts">
/**
 * OrderTable is the order list: the number (a link to the order, in mono),
 * the customer, the status with its alert on top and "Entrega prevista" are
 * the core of a row (admin v2); "Itens prontos" as "a de b" and the total
 * follow. The status words come from the
 * order's own workflow, the badge color from its phase; an order awaiting its
 * payment at checkout shows "Aguardando pagamento" instead (ADR 0046). An order made on the
 * store page carries the tag "Da loja" beside its number. On the phone each
 * order is a compact card (enc-cards--rows): number and status on the first
 * line, the customer on the second, then "Entrega prevista", "Itens prontos"
 * and the total.
 */
import type { OrderSummary } from '@encomendo/api'
import { AwaitingPaymentBadge, StatusBadge } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { formatCivilDate, formatMoney } from '../../../format'
import { worstAlert } from '../../../alerts'
import AlertBadge from '../../../components/AlertBadge.vue'

defineProps<{
  items: readonly OrderSummary[]
}>()
</script>

<template>
  <table class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked">
    <caption class="enc-visually-hidden">
      Pedidos da loja
    </caption>
    <thead>
      <tr>
        <th scope="col">
          Pedido
        </th>
        <th scope="col">
          Cliente
        </th>
        <th scope="col">
          Status
        </th>
        <th scope="col">
          Entrega prevista
        </th>
        <th
          scope="col"
          class="number"
        >
          Itens prontos
        </th>
        <th
          scope="col"
          class="number"
        >
          Total
        </th>
      </tr>
    </thead>
    <tbody>
      <tr
        v-for="order in items"
        :key="order.id"
      >
        <th
          scope="row"
          class="enc-cards__title"
        >
          <RouterLink
            class="code enc-row-link"
            :to="{ name: 'order', params: { orderId: order.id } }"
          >
            {{ order.number }}
          </RouterLink>
          <span
            v-if="order.origin === 'store'"
            class="from-store"
          >Da loja</span>
        </th>
        <td
          class="enc-cards__line"
          data-label="Cliente"
        >
          {{ order.customer.name }}
        </td>
        <td
          class="status enc-cards__aside"
          data-label="Status"
        >
          <span class="badges">
            <!-- A store page order waiting for its payment at checkout is not in the store's flow: the fixed word takes the status's place (ADR 0046). -->
            <AwaitingPaymentBadge v-if="order.awaitingPayment" />
            <StatusBadge
              v-else
              :label="order.status.label"
              :phase="order.status.phase"
            />
            <AlertBadge
              v-if="worstAlert(order.alerts) !== null"
              :kind="worstAlert(order.alerts) ?? 'at_risk'"
            />
          </span>
        </td>
        <td
          class="promise enc-cards__meta"
          data-label="Entrega prevista"
        >
          {{ formatCivilDate(order.deliveryDate) }}
        </td>
        <td
          class="number enc-number enc-cards__meta"
          data-label="Itens prontos"
        >
          {{ order.itemsReady }} de {{ order.itemsTotal }}
        </td>
        <td
          class="number enc-number enc-cards__meta"
          data-label="Total"
        >
          {{ formatMoney(order.total.cents, order.total.currency) }}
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
  font-weight: 600;
}
tbody th {
  font-weight: 400;
}
tbody tr:last-child :is(th, td) {
  border-bottom: 0;
}
th:first-child {
  padding-left: 0;
}
th:last-child,
td:last-child {
  padding-right: 0;
}
.promise {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.number {
  text-align: right;
}
.code {
  color: var(--enc-ink);
  font-family: var(--enc-font-mono);
  font-weight: 600;
  white-space: nowrap;
}
.from-store {
  margin-left: 8px;
  padding: 1px 6px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  font-weight: 600;
}
.badges {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
}

/* Phone: the cards of enc-cards (tokens.css); the number is the card's title and a 48 px target. */
@media (max-width: 640px) {
  th:first-child,
  th:last-child,
  td:last-child {
    padding: 0;
  }
  .number {
    text-align: left;
  }
  tbody th {
    display: flex;
    align-items: center;
  }
  .code {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
