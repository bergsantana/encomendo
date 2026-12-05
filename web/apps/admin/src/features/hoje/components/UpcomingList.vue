<script setup lang="ts">
/**
 * UpcomingList is "Próximas entregas": the active orders by delivery date, in
 * the server's order, on a sheet with "Ver todos os pedidos" at the head's end
 * (admin v2). The status words come from each order's own workflow
 * and its color from the phase; an alert sits on top of the status. On the
 * phone each order is a compact card (enc-cards--rows).
 */
import type { OrderSummary } from '@encomendo/api'
import { PageSection, StatusBadge } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { formatCivilDate } from '../../../format'
import { worstAlert } from '../../../alerts'
import AlertBadge from '../../../components/AlertBadge.vue'

defineProps<{
  orders: readonly OrderSummary[]
}>()
</script>

<template>
  <PageSection
    class="upcoming"
    title="Próximas entregas"
    surface
  >
    <template #actions>
      <RouterLink
        class="all"
        :to="{ name: 'orders' }"
      >
        Ver todos os pedidos
      </RouterLink>
    </template>
    <p
      v-if="orders.length === 0"
      class="muted"
    >
      Nenhuma entrega prevista.
    </p>
    <table
      v-else
      class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked"
    >
      <caption class="enc-visually-hidden">
        Próximas entregas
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
            Itens prontos
          </th>
          <th scope="col">
            Entrega
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="order in orders"
          :key="order.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="number enc-code enc-row-link"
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
            class="enc-cards__aside"
            data-label="Status"
          >
            <span class="status">
              <StatusBadge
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
            class="enc-number enc-cards__meta"
            data-label="Itens prontos"
          >
            {{ order.itemsReady }} de {{ order.itemsTotal }}
          </td>
          <td
            class="enc-number enc-cards__meta"
            data-label="Entrega"
          >
            {{ formatCivilDate(order.deliveryDate) }}
          </td>
        </tr>
      </tbody>
    </table>
  </PageSection>
</template>

<style scoped>
.muted {
  margin: 0;
  color: var(--enc-ink-secondary);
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
.all {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  color: var(--enc-ink);
  font-weight: 600;
}
.number {
  color: var(--enc-ink);
  font-weight: 600;
  white-space: nowrap;
}
.status {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
}

/* Phone: the cards of enc-cards (tokens.css); the order number is the card's title and a 48 px target. */
@media (max-width: 640px) {
  /* The cards are the sheets here, so the section's own sheet steps aside. */
  .upcoming.enc-section--surface {
    padding: 0;
    border: 0;
    border-radius: 0;
    background: none;
  }
  th:first-child,
  th:last-child,
  td:last-child {
    padding: 0;
  }
  .number {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
