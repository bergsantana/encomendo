<script setup lang="ts">
/**
 * ResultsPanel is "Resultados" on the ad's page: the totals since the start
 * ("Gasto", "Alcance" in people, "Impressões", "Cliques" and the kind's own
 * "Conversas" or "Contatos"), the choice of "Período" (the last 30 days, or up
 * to 90 days), and the days of that period, with the period's sums in the last
 * row and no "Alcance" sum: the same person may be reached on several days.
 * On a phone each day is a card. Days and sums are Meta's, as the API sends
 * them; nothing is added up here.
 *
 * "Pedidos" and "Valor dos pedidos" are the store's own orders that came by
 * this ad (not Meta's), over the ad's whole life, and "No período: {n} pedidos
 * · R$ {valor}" counts the chosen period above the table; the table by day has
 * no order column, because Meta's days and the store's may differ (ADR 0043,
 * phase 4).
 */
import type { Ad } from '@encomendo/api'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, ref, watch } from 'vue'

import { formatCivilDate, formatMoney } from '../../../format'
import { formatCount, ordersCount } from '../labels'

const props = defineProps<{
  ad: Ad
  /** custom is true while a period other than the last 30 days is shown. */
  custom: boolean
  periodError: string | null
  /** updatedText is "Atualizado às {hora}." or empty. */
  updatedText: string
}>()

const emit = defineEmits<{
  period: [from: string, to: string]
  reset: []
}>()

const from = ref(props.ad.results.from)
const to = ref(props.ad.results.to)
watch(
  () => props.ad.results,
  (results) => {
    from.value = results.from
    to.value = results.to
  },
)

/** extra is the column of the kind's own result: "Conversas" (WhatsApp), "Contatos" (Formulário), or none. */
const extra = computed(() => (props.ad.kind === 'whatsapp' ? 'conversations' : props.ad.kind === 'lead_form' ? 'leads' : null))
const extraLabel = computed(() => (extra.value === 'conversations' ? 'Conversas' : 'Contatos'))
const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)
/** ordersHint says which orders count: those of the page for a click ad, those of the Interessados for a form ad. */
const ordersHint = computed(() =>
  props.ad.kind === 'lead_form'
    ? 'Pedidos criados dos interessados deste anúncio. Pedidos cancelados não contam.'
    : 'Pedidos feitos na página da loja por quem chegou por este anúncio e aceitou a medição. Pedidos cancelados não contam.',
)
const periodOrders = computed(() => `${ordersCount(props.ad.results.totals.orders)} · ${money(props.ad.results.totals.ordersValue)}`)
</script>

<template>
  <div class="results">
    <dl class="totals">
      <div>
        <dt>Gasto</dt>
        <dd class="enc-number">
          {{ money(ad.totals.spend) }}
        </dd>
      </div>
      <div>
        <dt>Alcance (pessoas)</dt>
        <dd class="enc-number">
          {{ formatCount(ad.totals.reach ?? 0) }}
        </dd>
      </div>
      <div>
        <dt>Impressões</dt>
        <dd class="enc-number">
          {{ formatCount(ad.totals.impressions) }}
        </dd>
      </div>
      <div>
        <dt>Cliques</dt>
        <dd class="enc-number">
          {{ formatCount(ad.totals.clicks) }}
        </dd>
      </div>
      <div v-if="extra">
        <dt>{{ extraLabel }}</dt>
        <dd class="enc-number">
          {{ formatCount(ad.totals[extra]) }}
        </dd>
      </div>
      <div>
        <dt>Pedidos</dt>
        <dd class="enc-number">
          {{ formatCount(ad.totals.orders) }}
        </dd>
      </div>
      <div>
        <dt>Valor dos pedidos</dt>
        <dd class="enc-number">
          {{ money(ad.totals.ordersValue) }}
        </dd>
      </div>
    </dl>
    <p class="muted">
      {{ ordersHint }}
    </p>

    <form
      class="period"
      novalidate
      @submit.prevent="emit('period', from, to)"
    >
      <fieldset>
        <legend>Período</legend>
        <p class="muted">
          {{ custom ? `${formatCivilDate(ad.results.from)} a ${formatCivilDate(ad.results.to)}` : 'Últimos 30 dias' }}
        </p>
        <BaseInput
          v-model="from"
          type="date"
          label="De"
        />
        <BaseInput
          v-model="to"
          type="date"
          label="Até"
          :error="periodError"
          hint="Até 90 dias."
        />
        <div class="buttons">
          <BaseButton type="submit">
            Ver período
          </BaseButton>
          <BaseButton
            v-if="custom"
            variant="quiet"
            @click="emit('reset')"
          >
            Últimos 30 dias
          </BaseButton>
        </div>
      </fieldset>
    </form>

    <p>
      No período: <strong class="enc-number">{{ periodOrders }}</strong>
    </p>
    <p
      v-if="ad.results.days.length === 0"
      class="muted"
    >
      Nenhum resultado neste período.
    </p>
    <table
      v-else
      class="enc-cards enc-cards--rows"
    >
      <caption class="enc-visually-hidden">
        Resultados por dia
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Dia
          </th>
          <th
            scope="col"
            class="number"
          >
            Gasto
          </th>
          <th
            scope="col"
            class="number"
          >
            Alcance
          </th>
          <th
            scope="col"
            class="number"
          >
            Impressões
          </th>
          <th
            scope="col"
            class="number"
          >
            Cliques
          </th>
          <th
            v-if="extra"
            scope="col"
            class="number"
          >
            {{ extraLabel }}
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="day in ad.results.days"
          :key="day.day"
        >
          <th
            scope="row"
            class="enc-cards__title"
          >
            {{ formatCivilDate(day.day) }}
          </th>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Gasto"
          >
            {{ money(day.spend) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Alcance"
          >
            {{ formatCount(day.reach) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Impressões"
          >
            {{ formatCount(day.impressions) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Cliques"
          >
            {{ formatCount(day.clicks) }}
          </td>
          <td
            v-if="extra"
            class="number enc-number enc-cards__meta"
            :data-label="extraLabel"
          >
            {{ formatCount(day[extra]) }}
          </td>
        </tr>
        <tr class="sum">
          <th
            scope="row"
            class="enc-cards__title"
          >
            Total do período
          </th>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Gasto"
          >
            {{ money(ad.results.totals.spend) }}
          </td>
          <td class="number enc-cards__meta no-sum">
            <span aria-hidden="true">—</span>
            <span class="enc-visually-hidden">Sem soma de alcance</span>
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Impressões"
          >
            {{ formatCount(ad.results.totals.impressions) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Cliques"
          >
            {{ formatCount(ad.results.totals.clicks) }}
          </td>
          <td
            v-if="extra"
            class="number enc-number enc-cards__meta"
            :data-label="extraLabel"
          >
            {{ formatCount(ad.results.totals[extra]) }}
          </td>
        </tr>
      </tbody>
    </table>
    <p
      v-if="updatedText"
      class="muted"
    >
      {{ updatedText }}
    </p>
  </div>
</template>

<style scoped>
.results {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
}
p,
dl,
dd {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.totals {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-3) var(--enc-space-5);
}
.totals dt {
  color: var(--enc-ink-secondary);
}
.totals dd {
  font-size: var(--enc-text-stat, 20px);
  font-weight: 700;
}
.period fieldset {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--enc-space-2) var(--enc-space-3);
  margin: 0;
  padding: 0;
  border: 0;
}
.period legend {
  padding: 0;
  font-weight: 600;
}
.period legend + p {
  flex: 1 1 100%;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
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
tbody th {
  font-weight: 400;
}
.number {
  text-align: right;
}
.sum th,
.sum td {
  font-weight: 700;
}

@media (max-width: 640px) {
  .number {
    text-align: left;
  }
  table.enc-cards tbody td.no-sum {
    display: none;
  }
  .period fieldset {
    flex-direction: column;
    align-items: stretch;
  }
  .buttons {
    flex-direction: column;
  }
}
</style>
