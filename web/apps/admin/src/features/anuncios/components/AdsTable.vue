<script setup lang="ts">
/**
 * AdsTable is the list of Anúncios: the name (a link to the ad, whole row
 * clickable), what it shows and its kind, the status, "R$ {valor} por dia", the
 * dates, "Gasto hoje", "Gasto total", the kind's main result and "{n} pedidos ·
 * R$ {valor}" (counted from the store's own orders). An active ad
 * before its start says "Começa em {data}". On the phone each ad is a compact
 * card (enc-cards--rows): name and status, then what it shows, then budget and
 * dates, then the two spends and the result. Values are the API's; nothing is
 * added up here.
 */
import type { AdSummary } from '@encomendo/api'
import { RouterLink } from 'vue-router'

import { formatCivilDate, formatMoney } from '../../../format'
import { datesWord, keyResultWord, kindWord, ordersWord, targetWord } from '../labels'
import AdStatusBadge from './AdStatusBadge.vue'

defineProps<{
  items: readonly AdSummary[]
  /** today is the store's day, to tell an active ad that has not started yet. */
  today: string
}>()
</script>

<template>
  <div class="sheet">
    <table class="enc-cards enc-cards--rows enc-cards--aside enc-rows-linked">
      <caption class="enc-visually-hidden">
        Anúncios da loja
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Anúncio
          </th>
          <th scope="col">
            O que mostra
          </th>
          <th scope="col">
            Status
          </th>
          <th
            scope="col"
            class="number"
          >
            Orçamento
          </th>
          <th scope="col">
            Datas
          </th>
          <th
            scope="col"
            class="number"
          >
            Gasto hoje
          </th>
          <th
            scope="col"
            class="number"
          >
            Gasto total
          </th>
          <th
            scope="col"
            class="number"
          >
            Resultado
          </th>
          <th
            scope="col"
            class="number"
          >
            Pedidos
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="ad in items"
          :key="ad.id"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            <RouterLink
              class="enc-row-link name"
              :to="{ name: 'ad', params: { adId: ad.id } }"
            >
              {{ ad.name }}
            </RouterLink>
          </th>
          <td
            class="enc-cards__line"
            data-label="O que mostra"
          >
            {{ targetWord(ad.target) }} · {{ kindWord[ad.kind] }}
          </td>
          <td
            class="enc-cards__aside"
            data-label="Status"
          >
            <AdStatusBadge :status="ad.status" />
            <span
              v-if="ad.status === 'active' && ad.schedule.start > today"
              class="starts"
            >Começa em {{ formatCivilDate(ad.schedule.start) }}</span>
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Orçamento"
          >
            {{ formatMoney(ad.dailyBudget.cents, ad.dailyBudget.currency) }} por dia
          </td>
          <td
            class="enc-cards__meta"
            data-label="Datas"
          >
            {{ datesWord(ad.schedule) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Gasto hoje"
          >
            {{ formatMoney(ad.spendToday.cents, ad.spendToday.currency) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Gasto total"
          >
            {{ formatMoney(ad.spendTotal.cents, ad.spendTotal.currency) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Resultado"
          >
            {{ keyResultWord(ad.keyResult) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Pedidos"
          >
            {{ ordersWord(ad.orders, ad.ordersValue) }}
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
/* The list is a white sheet on the ground (admin v2); on a phone each ad is its own card instead. */
.sheet {
  padding: 4px 8px;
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
.number {
  text-align: right;
}
@media (min-width: 641px) {
  tbody tr:last-child > th,
  tbody tr:last-child > td {
    border-bottom: 0;
  }
}
.name {
  color: var(--enc-ink);
  font-weight: 600;
}
.starts {
  display: block;
  margin-top: 2px;
  color: var(--enc-ink-secondary);
}

/* Phone: the cards of enc-cards (tokens.css); the name is the card's title and a 48 px target. */
@media (max-width: 640px) {
  .sheet {
    padding: 0;
    border: 0;
    background: none;
  }
  .number {
    text-align: left;
  }
  tbody th {
    display: flex;
    align-items: center;
  }
  .name {
    display: flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
  .starts {
    display: inline;
    margin: 0 0 0 var(--enc-space-2);
  }
}
</style>
