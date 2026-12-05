<script setup lang="ts">
/**
 * PaymentsPanel is "Pagamentos": Total, Sinal, Pago, Saldo and "Valor a
 * devolver" as the API computed them (and "Custo" and "Margem" only when it
 * sent them, which is for the owner), the payments with "Anulado" on a voided
 * one, and the buttons: "Registrar pagamento", "Anular" (owner) and "Liberar
 * sem sinal" (owner, while the deposit is awaited). A payment Asaas made
 * (`online`, found through its Cobrança) says "(Asaas)" and its installments
 * under "Forma", the "Acréscimo do cartão" the client paid and "Devolvido" for a
 * part given back; it has no "Anular" (real money goes back through
 * "Devolver pelo Asaas", the owner's). A card payment made with the
 * anticipation on adds "Antecipação: cerca de R$ {valor}" (the API sends it to
 * the Dono only). A store page order (`onlineOnly`) is paid only through Asaas
 * (ADR 0048): in place of "Registrar pagamento" a sentence says so, and with no
 * approved account it says charging is not possible, with "Ir para Pagamento"
 * for the Dono. The slot holds "Cobranças".
 */
import type { Order } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import { formatDate, formatMargin, formatMoney } from '../../../format'
import { paymentKindLabel, paymentMethodLabel } from '../../../paymentLabels'
import { holdsMoney, onlineForm, type OnlinePayment } from '../charges'

const props = withDefaults(
  defineProps<{
    order: Order
    timeZone?: string
    canRecord: boolean
    canVoid: boolean
    canRelease: boolean
    busy: boolean
    /** online maps an order payment to the Asaas attempt that made it; empty where there is no online payment. */
    online?: ReadonlyMap<string, OnlinePayment>
    /** canRefund offers "Devolver pelo Asaas" on an online payment (the Dono). */
    canRefund?: boolean
    /** accountApproved is whether the store's Asaas account is approved, as the Cobranças list says; null while it is not read. */
    accountApproved?: boolean | null
    /** canOpenPayment offers "Ir para Pagamento" (the Dono). */
    canOpenPayment?: boolean
  }>(),
  { timeZone: undefined, online: () => new Map(), canRefund: false, accountApproved: null, canOpenPayment: false },
)

const emit = defineEmits<{
  record: []
  void: [paymentId: string]
  release: []
  refund: [chargeId: string, attemptId: string]
}>()

/** rows are the payments, each with the Asaas attempt that made it (undefined for one recorded by hand) and its Cobrança. */
const rows = computed(() =>
  props.order.payments.map((payment) => {
    const found = props.online.get(payment.id)
    return { payment, attempt: found?.attempt, chargeId: found?.charge.id }
  }),
)

const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)

/** onlineOnly is true for a store page order: it is paid only through Asaas, so there is no "Registrar pagamento". */
const onlineOnly = computed(() => props.order.onlineOnly === true)
/** cannotCharge is true while the store has no approved account, so nothing can be charged either. */
const cannotCharge = computed(() => props.accountApproved === false)
</script>

<template>
  <PageSection
    class="payments"
    title="Pagamentos"
    aria-label="Pagamentos"
  >
    <dl>
      <div>
        <dt>Total</dt>
        <dd class="enc-number">
          {{ money(order.total) }}
        </dd>
      </div>
      <div>
        <dt>Sinal</dt>
        <dd class="enc-number">
          {{ money(order.depositDue) }} ({{ order.depositPercent }}%)
        </dd>
      </div>
      <div>
        <dt>Pago</dt>
        <dd class="enc-number">
          {{ money(order.paid) }}
        </dd>
      </div>
      <div>
        <dt>Saldo</dt>
        <dd class="enc-number">
          {{ money(order.balanceDue) }}
        </dd>
      </div>
      <div v-if="order.refundDue.cents > 0">
        <dt>Valor a devolver</dt>
        <dd class="enc-number">
          {{ money(order.refundDue) }}
        </dd>
      </div>
      <div v-if="order.cost !== undefined">
        <dt>Custo</dt>
        <dd class="enc-number">
          {{ order.cost === null ? '—' : money(order.cost) }}
        </dd>
      </div>
      <div v-if="order.margin !== undefined">
        <dt>Margem</dt>
        <dd class="enc-number">
          {{ order.margin === null ? '—' : formatMargin(order.margin, order.total.currency) }}
        </dd>
      </div>
    </dl>

    <table
      v-if="order.payments.length > 0"
      class="enc-cards enc-cards--rows enc-cards--aside"
    >
      <caption class="enc-visually-hidden">
        Pagamentos do pedido
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Data
          </th>
          <th scope="col">
            Tipo
          </th>
          <th scope="col">
            Forma
          </th>
          <th
            scope="col"
            class="number"
          >
            Valor
          </th>
          <th scope="col">
            Registrado por
          </th>
          <th scope="col">
            Ações
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="{ payment, attempt, chargeId } in rows"
          :key="payment.id"
          :data-voided="payment.voided ? 'true' : 'false'"
        >
          <td
            class="enc-cards__meta"
            data-label="Data"
          >
            {{ formatDate(payment.recordedAt, timeZone) }}
          </td>
          <td
            class="kind enc-cards__title"
            data-label="Tipo"
          >
            {{ paymentKindLabel(payment.kind) }}
            <span
              v-if="payment.voided"
              class="voided"
            >Anulado<span
              v-if="payment.voided.reason"
              class="reason"
            >: {{ payment.voided.reason }}</span></span>
          </td>
          <td
            class="enc-cards__meta forma"
            data-label="Forma"
          >
            <!-- One flex child inside the phone card's inline-flex cell, so the extra lines stack instead of lining up sideways. -->
            <span class="forma__text">
              <template v-if="attempt">
                {{ onlineForm(attempt) }}
                <span
                  v-if="attempt.cardSurcharge.cents > 0"
                  class="extra"
                >Acréscimo do cartão: {{ money(attempt.cardSurcharge) }}</span>
                <span
                  v-if="attempt.refunded.cents > 0"
                  class="extra"
                >Devolvido {{ money(attempt.refunded) }}</span>
                <span
                  v-if="attempt.anticipationCents !== undefined"
                  class="extra"
                >Antecipação: cerca de {{ money({ cents: attempt.anticipationCents, currency: attempt.amount.currency }) }}{{ attempt.anticipationEstimated ? ' (estimado)' : '' }}</span>
              </template>
              <template v-else>
                {{ paymentMethodLabel(payment.method) }}
              </template>
            </span>
          </td>
          <td
            class="number enc-number enc-cards__aside"
            data-label="Valor"
          >
            {{ money(payment.amount) }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="Registrado por"
          >
            {{ attempt ? 'O sistema' : payment.recordedBy.name }}
          </td>
          <td class="enc-cards__actions">
            <BaseButton
              v-if="canVoid && !payment.voided && !attempt"
              :disabled="busy"
              :aria-label="`Anular o pagamento de ${money(payment.amount)}`"
              @click="emit('void', payment.id)"
            >
              Anular
            </BaseButton>
            <BaseButton
              v-else-if="canRefund && !payment.voided && attempt && chargeId && holdsMoney(attempt)"
              :disabled="busy"
              :aria-label="`Devolver pelo Asaas o pagamento de ${money(payment.amount)}`"
              @click="emit('refund', chargeId ?? '', attempt?.id ?? '')"
            >
              Devolver pelo Asaas
            </BaseButton>
          </td>
        </tr>
      </tbody>
    </table>

    <div class="buttons">
      <BaseButton
        v-if="canRecord && !onlineOnly"
        :disabled="busy"
        @click="emit('record')"
      >
        Registrar pagamento
      </BaseButton>
      <BaseButton
        v-if="canRelease"
        :disabled="busy"
        @click="emit('release')"
      >
        Liberar sem sinal
      </BaseButton>
    </div>

    <p
      v-if="canRecord && onlineOnly"
      class="online-only"
    >
      <template v-if="cannotCharge">
        Pedido da página da loja: pago só pelo Asaas. Não é possível cobrar enquanto a conta do Asaas da loja não estiver aprovada.
        <RouterLink
          v-if="canOpenPayment"
          :to="{ name: 'settings', hash: '#pagamento' }"
        >Ir para Pagamento</RouterLink>
      </template>
      <template v-else>
        Pedido da página da loja: pago só pelo Asaas. Para o saldo, use Cobrar pelo Asaas.
      </template>
    </p>

    <slot />
  </PageSection>
</template>

<style scoped>
.payments {
  width: 100%;
}
dl {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 24px;
  margin: 0;
}
dl div {
  display: flex;
  gap: 8px;
}
dt {
  color: var(--enc-ink-secondary);
}
dd {
  margin: 0;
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
tr[data-voided='true'] .number {
  text-decoration: line-through;
}
.voided {
  display: inline-block;
  margin-left: 6px;
  padding: 0 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-neutral-fill);
  box-shadow: inset 0 0 0 1px var(--enc-secondary-border);
  color: var(--enc-ink-secondary);
  font-weight: 600;
}
.reason {
  font-weight: 400;
}
.extra {
  display: block;
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.online-only {
  margin: 0;
  color: var(--enc-ink-secondary);
}

@media (max-width: 640px) {
  /* The link is a thumb target on a phone: as tall as a control, text centred. */
  .online-only a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
  dl {
    flex-direction: column;
  }
  .number {
    text-align: left;
  }
  /* Compact payment cards: "Tipo" (with "Anulado") is the title, "Valor" sits beside it, so neither needs a caption on screen. */
  table.enc-cards--rows tbody td.kind[data-label]::before {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  table.enc-cards--rows tbody td.kind {
    font-weight: 600;
  }
  /* A zero-height full-width item between "Valor" (order 2) and the meta cells (order 4) breaks the line, so date, method and author never climb beside the amount. */
  table.enc-cards--rows tbody tr::after {
    content: '';
    order: 3;
    flex: 0 0 100%;
    height: 0;
    margin-top: -4px;
  }
  /* The cell may take the whole line and wrap its text, so a long extra line never widens the page. */
  table.enc-cards--rows tbody td.forma {
    flex: 0 1 auto;
    min-width: 0;
    max-width: 100%;
  }
  table.enc-cards--rows tbody td.enc-cards__actions:empty {
    display: none;
  }
  .buttons {
    flex-direction: column;
  }
}
</style>
