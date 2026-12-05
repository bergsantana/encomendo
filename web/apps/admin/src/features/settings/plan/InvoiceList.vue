<script setup lang="ts">
/**
 * InvoiceList is "Faturas": the Encomendo invoices of the store, newest first,
 * with the period, the plan, the amount and the state ("Paga em …", "Em aberto
 * · vence …", "Vencida", "Cancelada"), and the kind as a second line. An open
 * invoice has "Pagar" (Pix, boleto or a card in full, on Asaas's page) and, on
 * a yearly plan, "Pagar no cartão em até 12x". An invoice paid in
 * installments says so, with its "Acréscimo do cartão". The states ("Vencida"
 * included), the days and the amounts are the API's and are never worked out
 * here.
 */
import type { BillingInvoice } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'

import { formatCivilDate } from '../../../format'
import { installmentsLine, invoiceKind, invoiceState, money, planLabel } from './labels'

defineProps<{
  invoices: readonly BillingInvoice[]
  /** loaded is true once a read answered, so "Nenhuma fatura ainda." never shows before it. */
  loaded: boolean
  /** paying is the invoice whose Asaas page is opening. */
  paying: string | null
  hasMore: boolean
  loadingMore: boolean
  error: string | null
}>()

const emit = defineEmits<{
  pay: [invoice: BillingInvoice]
  installments: [invoice: BillingInvoice]
  more: []
}>()

const period = (invoice: BillingInvoice): string => `${formatCivilDate(invoice.periodStart)} a ${formatCivilDate(invoice.periodEnd)}`
</script>

<template>
  <div class="invoices">
    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>
    <p
      v-if="loaded && invoices.length === 0 && !error"
      class="muted"
    >
      Nenhuma fatura ainda.
    </p>
    <table
      v-if="invoices.length > 0"
      class="enc-cards enc-cards--rows enc-cards--aside"
    >
      <caption class="enc-visually-hidden">
        Faturas
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Período
          </th>
          <th scope="col">
            Plano
          </th>
          <th
            scope="col"
            class="number"
          >
            Valor
          </th>
          <th scope="col">
            Situação
          </th>
          <th scope="col">
            Ações
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="invoice in invoices"
          :key="invoice.id"
        >
          <td
            class="enc-cards__title"
            data-label="Período"
          >
            {{ period(invoice) }}
            <span class="kind">{{ invoiceKind(invoice.kind) }}</span>
          </td>
          <td
            class="enc-cards__line"
            data-label="Plano"
          >
            {{ planLabel(invoice.plan) }}
          </td>
          <td
            class="number enc-number enc-cards__meta"
            data-label="Valor"
          >
            {{ money(invoice.amountCents) }}
          </td>
          <td
            class="enc-cards__aside"
            data-label="Situação"
          >
            {{ invoiceState(invoice) }}
            <span
              v-if="installmentsLine(invoice)"
              class="kind"
            >{{ installmentsLine(invoice) }}</span>
          </td>
          <td
            class="enc-cards__actions"
            data-label="Ações"
          >
            <div
              v-if="invoice.state === 'open'"
              class="actions"
            >
              <div class="pay">
                <BaseButton
                  :disabled="paying !== null"
                  :aria-label="`Pagar fatura de ${period(invoice)}`"
                  @click="emit('pay', invoice)"
                >
                  {{ paying === invoice.id ? 'Abrindo…' : 'Pagar' }}
                </BaseButton>
                <span class="hint">Pix, boleto ou cartão à vista, na página do Asaas.</span>
              </div>
              <BaseButton
                v-if="invoice.allowsInstallments"
                :disabled="paying !== null"
                :aria-label="`Pagar no cartão em até 12x a fatura de ${period(invoice)}`"
                @click="emit('installments', invoice)"
              >
                Pagar no cartão em até 12x
              </BaseButton>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
    <BaseButton
      v-if="hasMore"
      :disabled="loadingMore"
      @click="emit('more')"
    >
      {{ loadingMore ? 'Carregando…' : 'Ver faturas mais antigas' }}
    </BaseButton>
  </div>
</template>

<style scoped>
.invoices {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
}
.invoices > table {
  align-self: stretch;
}
p {
  margin: 0;
}
.muted,
.hint,
.kind {
  color: var(--enc-ink-secondary);
}
.kind {
  display: block;
  font-weight: 400;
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
  vertical-align: top;
}
thead th {
  color: var(--enc-ink-secondary);
}
.number {
  text-align: right;
}
.pay {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-1);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .number {
    text-align: left;
  }
  .actions,
  .pay {
    align-items: stretch;
    width: 100%;
  }
  .actions {
    flex-direction: column;
  }
  .invoices > .enc-button {
    align-self: stretch;
  }
}
</style>
