<script setup lang="ts">
/**
 * FeeSummary is "Taxa do Encomendo": this month's total and number of
 * payments, and "Ver por mês", a table of the last months with "Mês",
 * "Pagamentos", "Recebido pela loja", "Taxa do Encomendo" and "Devolvida". The
 * figures are the API's (owner only); the screen adds nothing up.
 */
import type { MonthFeeList } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { formatFeeRate, formatMoney, formatMonth } from '../../../format'

type Month = MonthFeeList['items'][number]

const props = defineProps<{
  /** thisMonth is the fee list asked for one month; null when the month has no online payment yet. */
  thisMonth: Month | null
  /** months is the list "Ver por mês" shows; null until it is read. */
  months: readonly Month[] | null
  monthsError: string | null
  currency: string
  /** feeBasisPoints is the store's Taxa do Encomendo, for "{taxa} de cada pagamento online" (ADR 0048). */
  feeBasisPoints: number
}>()

const emit = defineEmits<{ openMonths: [] }>()

const shown = ref(false)
const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)
const total = computed(() => (props.thisMonth === null ? formatMoney(0, props.currency) : money(props.thisMonth.fee)))
const count = computed(() => props.thisMonth?.payments ?? 0)

function toggle(): void {
  shown.value = !shown.value
  if (shown.value) emit('openMonths')
}
</script>

<template>
  <PageSection
    surface
    :level="3"
    title="Taxa do Encomendo"
  >
    <div class="fees">
      <p class="enc-number">
        Este mês: {{ total }} em {{ count === 1 ? '1 pagamento' : `${count} pagamentos` }}.
      </p>
      <p class="hint">
        {{ formatFeeRate(feeBasisPoints) }} de cada pagamento online, já descontado no Asaas. Pagamentos registrados à mão, só em pedidos feitos pela equipe, não pagam a taxa.
      </p>
      <BaseButton
        variant="quiet"
        aria-controls="fees-by-month"
        :aria-expanded="shown"
        @click="toggle"
      >
        {{ shown ? 'Esconder os meses' : 'Ver por mês' }}
      </BaseButton>
      <div
        v-if="shown"
        id="fees-by-month"
      >
        <p
          v-if="monthsError"
          role="alert"
          class="error"
        >
          {{ monthsError }}
        </p>
        <p
          v-else-if="months === null"
          role="status"
        >
          Carregando…
        </p>
        <p
          v-else-if="months.length === 0"
          class="hint"
        >
          Ainda não há pagamentos online.
        </p>
        <table
          v-else
          class="enc-cards enc-cards--rows"
        >
          <caption class="enc-visually-hidden">
            Taxa do Encomendo por mês
          </caption>
          <thead>
            <tr>
              <th scope="col">
                Mês
              </th>
              <th
                scope="col"
                class="number"
              >
                Pagamentos
              </th>
              <th
                scope="col"
                class="number"
              >
                Recebido pela loja
              </th>
              <th
                scope="col"
                class="number"
              >
                Taxa do Encomendo
              </th>
              <th
                scope="col"
                class="number"
              >
                Devolvida
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="month in months"
              :key="month.month"
            >
              <td
                class="enc-cards__title"
                data-label="Mês"
              >
                {{ formatMonth(month.month) }}
              </td>
              <td
                class="number enc-number enc-cards__meta"
                data-label="Pagamentos"
              >
                {{ month.payments }}
              </td>
              <td
                class="number enc-number enc-cards__meta"
                data-label="Recebido pela loja"
              >
                {{ money(month.received) }}
              </td>
              <td
                class="number enc-number enc-cards__meta"
                data-label="Taxa do Encomendo"
              >
                {{ money(month.fee) }}
              </td>
              <td
                class="number enc-number enc-cards__meta"
                data-label="Devolvida"
              >
                {{ money(month.feeReturned) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </PageSection>
</template>

<style scoped>
.fees {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
.fees > div {
  align-self: stretch;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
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
.number {
  text-align: right;
}

@media (max-width: 640px) {
  .number {
    text-align: left;
  }
}
</style>
