<script setup lang="ts">
/**
 * CustomerTable is the customer list on a white sheet: name (the link that
 * opens the customer, so the name is the obvious entry point), WhatsApp, how
 * many orders, and the last one's date, each in a column that keeps its place.
 * A customer without an order shows "—" for the last. On the phone each row is
 * a card with the name first and a caption on every other value.
 */
import type { CustomerSummary } from '@encomendo/api'
import { RouterLink } from 'vue-router'

import { formatDate } from '../../../format'
import { formatWhatsapp } from '../../../phone'

defineProps<{
  items: readonly CustomerSummary[]
  /** timeZone is the store's, so "Último pedido" shows the day the store lived it. */
  timeZone?: string
}>()
</script>

<template>
  <div class="sheet">
    <table class="enc-cards enc-cards--rows enc-rows-linked">
      <caption class="enc-visually-hidden">
        Clientes da loja
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Nome
          </th>
          <th scope="col">
            WhatsApp
          </th>
          <th
            scope="col"
            class="number"
          >
            Pedidos
          </th>
          <th scope="col">
            Último pedido
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="customer in items"
          :key="customer.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="name enc-row-link"
              :to="{ name: 'customer', params: { customerId: customer.id } }"
            >
              {{ customer.name }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__meta"
            data-label="WhatsApp"
          >
            {{ formatWhatsapp(customer.phone) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Pedidos"
          >
            {{ customer.orders }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="Último pedido"
          >
            {{ customer.lastOrderAt === undefined ? '—' : formatDate(customer.lastOrderAt, timeZone) }}
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.sheet {
  box-sizing: border-box;
  width: 100%;
  padding: 0 19px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
table {
  width: 100%;
  border-collapse: collapse;
  font-family: var(--enc-font-condensed);
  font-size: var(--enc-table-size, 13px);
}
th,
td {
  padding: 14px 12px;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
}
th:first-child,
td:first-child {
  width: 40%;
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
.number {
  text-align: right;
}
.name {
  color: var(--enc-ink);
  font-weight: 600;
  text-underline-offset: 3px;
  overflow-wrap: anywhere;
}

/* Phone: the sheet gives way to the cards of enc-cards--rows (tokens.css); the name is the title and a 48 px target. */
@media (max-width: 640px) {
  .sheet {
    padding: 0;
    border: 0;
    background: transparent;
  }
  th:first-child,
  td:first-child {
    width: auto;
  }
  .number {
    text-align: left;
  }
  .name {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
