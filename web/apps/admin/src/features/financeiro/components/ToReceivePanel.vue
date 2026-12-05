<script setup lang="ts">
/**
 * ToReceivePanel is "A receber" and "A devolver", each on its own sheet: the
 * balances still due on active orders, whatever the period (the sheet's scope
 * line says so; the server's total is the display figure, then how many orders
 * and the list by delivery date, each with its own balance), and the orders
 * with "Valor a devolver", when there are any. Nothing is added up here.
 */
import type { FinanceSummary } from '@encomendo/api'
import { PageSection, StatusBadge } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { formatCivilDate, formatMoney } from '../../../format'

defineProps<{
  toReceive: FinanceSummary['toReceive']
  toRefund: FinanceSummary['toRefund']
}>()
</script>

<template>
  <PageSection
    class="to-receive"
    aria-label="A receber"
    title="A receber"
    surface
  >
    <p class="scope">
      Saldos dos pedidos ativos.
    </p>
    <p class="total enc-number">
      {{ formatMoney(toReceive.total.cents, toReceive.total.currency) }}
    </p>
    <p class="muted">
      {{ toReceive.orders === 1 ? '1 pedido com saldo' : `${toReceive.orders} pedidos com saldo` }}
    </p>
    <table
      v-if="toReceive.list.length > 0"
      class="enc-cards enc-cards--rows"
    >
      <caption class="enc-visually-hidden">
        Pedidos com saldo a receber
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Pedido
          </th>
          <th scope="col">
            Cliente
          </th>
          <th
            scope="col"
            class="amount"
          >
            Saldo
          </th>
          <th scope="col">
            Entrega prevista
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="order in toReceive.list"
          :key="order.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="number enc-code"
              :to="{ name: 'order', params: { orderId: order.id } }"
            >
              {{ order.number }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__line"
            data-label="Cliente"
          >
            {{ order.customer.name }}
          </td>
          <td
            class="amount enc-number enc-cards__meta"
            data-label="Saldo"
          >
            {{ formatMoney(order.balanceDue.cents, order.balanceDue.currency) }}
          </td>
          <td
            class="enc-number enc-cards__meta"
            data-label="Entrega prevista"
          >
            {{ formatCivilDate(order.deliveryDate) }}
          </td>
        </tr>
      </tbody>
    </table>
  </PageSection>

  <PageSection
    v-if="toRefund.length > 0"
    class="to-refund"
    aria-label="A devolver"
    title="A devolver"
    surface
  >
    <table class="enc-cards enc-cards--rows enc-cards--aside">
      <caption class="enc-visually-hidden">
        Pedidos com valor a devolver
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
          <th
            scope="col"
            class="amount"
          >
            Valor a devolver
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="entry in toRefund"
          :key="entry.order.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="number enc-code"
              :to="{ name: 'order', params: { orderId: entry.order.id } }"
            >
              {{ entry.order.number }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__line"
            data-label="Cliente"
          >
            {{ entry.order.customer.name }}
          </td>
          <td
            class="enc-cards__aside"
            data-label="Status"
          >
            <StatusBadge
              :label="entry.order.status.label"
              :phase="entry.order.status.phase"
            />
          </td>
          <td
            class="amount enc-number enc-cards__meta"
            data-label="Valor a devolver"
          >
            {{ formatMoney(entry.amount.cents, entry.amount.currency) }}
          </td>
        </tr>
      </tbody>
    </table>
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.muted,
.scope {
  color: var(--enc-ink-secondary);
}
/* The scope line belongs to the title: it closes up the sheet's gap under the heading. */
.scope {
  margin-top: calc(var(--enc-space-1) - var(--enc-space-3));
}
/* The balance is the figure of the sheet; the count sits right under it. */
.total {
  margin-top: var(--enc-space-1);
  font-size: var(--enc-text-display, 36px);
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -0.03em;
}
.total + .muted {
  margin-top: calc(var(--enc-space-2) - var(--enc-space-3));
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
th:first-child,
td:first-child {
  padding-left: 0;
}
th:last-child,
td:last-child {
  padding-right: 0;
}
tbody tr:last-child > * {
  border-bottom: 0;
}
thead th {
  color: var(--enc-ink-secondary);
}
tbody th {
  font-weight: 400;
}
.amount {
  text-align: right;
}
.number {
  color: var(--enc-ink);
  font-weight: 600;
}

/*
 * Phone: the compact rows of enc-cards (tokens.css) inside the sheet, so a row is
 * a line with a hairline under it, not a second bordered card in the sheet; the
 * order number is the row's title and a 48 px target.
 */
@media (max-width: 640px) {
  table.enc-cards tbody tr {
    margin: 0;
    padding: 8px 0;
    border: 0;
    border-bottom: 1px solid var(--enc-hairline);
    border-radius: 0;
    background: transparent;
  }
  table.enc-cards tbody tr:last-child {
    border-bottom: 0;
  }
  .amount {
    text-align: left;
  }
  .number {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
