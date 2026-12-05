<script setup lang="ts">
/**
 * ReceivedPanel is "Recebido no período": the total the server counted, then
 * the same money by type ("Sinal", "Saldo") and by form ("Pix", "Dinheiro"…),
 * each line as the server sent it: the forms recorded by hand first, then
 * the ones made through Asaas ("Pix (Asaas)", "Cartão (Asaas)"). Voided
 * payments are not in it. "Acréscimo do cartão", what clients paid on top for
 * the card installments, is a line of its own, in no total. A period with
 * nothing says "Nenhum pagamento neste período." It is a report inside the
 * "Resultado do período" sheet: a heading and a hairline above, never a sheet.
 */
import type { FinanceSummary } from '@encomendo/api'

import { formatMoney } from '../../../format'
import { paymentKindLabel, receivedMethodLabel } from '../../../paymentLabels'

const props = defineProps<{
  received: FinanceSummary['received']
}>()

const empty = (): boolean => props.received.byKind.length === 0 && props.received.byMethod.length === 0
</script>

<template>
  <section
    class="received"
    aria-labelledby="received-title"
  >
    <h3 id="received-title">
      Recebido no período
    </h3>
    <p
      v-if="empty()"
      class="muted"
    >
      Nenhum pagamento neste período.
    </p>
    <template v-else>
      <p class="total enc-number">
        {{ formatMoney(received.total.cents, received.total.currency) }}
      </p>
      <div class="groups">
        <table>
          <caption>
            Por tipo
          </caption>
          <tbody>
            <tr
              v-for="entry in received.byKind"
              :key="entry.key"
            >
              <th scope="row">
                {{ paymentKindLabel(entry.key) }}
              </th>
              <td class="enc-number">
                {{ formatMoney(entry.total.cents, entry.total.currency) }}
              </td>
            </tr>
          </tbody>
        </table>
        <table>
          <caption>
            Por forma
          </caption>
          <tbody>
            <tr
              v-for="entry in received.byMethod"
              :key="`${entry.key}-${entry.online}`"
            >
              <th scope="row">
                {{ receivedMethodLabel(entry.key, entry.online) }}
              </th>
              <td class="enc-number">
                {{ formatMoney(entry.total.cents, entry.total.currency) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p
        v-if="received.cardSurcharge.cents > 0"
        class="surcharge"
      >
        <span>Acréscimo do cartão</span>{{ ' ' }}
        <strong class="enc-number">{{ formatMoney(received.cardSurcharge.cents, received.cardSurcharge.currency) }}</strong>{{ ' ' }}
        <span class="muted">Pago pelos clientes no parcelamento. Não entra nos totais acima.</span>
      </p>
    </template>
  </section>
</template>

<style scoped>
.received {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 13px;
  border-top: 1px solid var(--enc-hairline);
}
h3,
p {
  margin: 0;
}
h3 {
  font-size: 15px;
}
.muted {
  color: var(--enc-ink-secondary);
}
.total {
  font-size: var(--enc-text-stat, 28px);
  line-height: 32px;
}
.surcharge {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 12px;
}
.groups {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 32px;
}
table {
  flex: 1 1 160px;
  min-width: 0;
  border-collapse: collapse;
  font-family: var(--enc-font-condensed);
  font-size: var(--enc-table-size, 13px);
}
caption {
  padding: 4px 0;
  color: var(--enc-ink-secondary);
  text-align: left;
}
th,
td {
  padding: 6px 12px 6px 0;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
  font-weight: 400;
}
td {
  text-align: right;
}

/* Phone: the two tables stack and take the width. */
@media (max-width: 640px) {
  .groups {
    flex-direction: column;
  }
  table {
    flex: none;
    width: 100%;
  }
}
</style>
