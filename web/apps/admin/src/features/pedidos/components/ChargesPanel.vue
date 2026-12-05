<script setup lang="ts">
/**
 * ChargesPanel is "Cobranças" inside "Pagamentos": the order's online
 * Cobranças (Criada em, O quê, Valor, Situação in icon and word, and for the
 * Dono the Taxa do Encomendo), the notices "A devolver" and "Contestada", and
 * the buttons "Cobrar pelo Asaas", "Enviar pelo WhatsApp" and "Cancelar
 * cobrança" on an open one, "Criar outra cobrança" on an expired one and
 * (Dono) "Devolver pelo Asaas". Each row also lists what was done to the
 * Cobrança ("Ana criou uma cobrança de R$ 300,00"), from its `events`.
 * The states, the amounts and the fee are the API's. The Taxa do Encomendo
 * column shows only when the API sent a fee, which is for the Dono alone.
 */
import type { OrderCharge } from '@encomendo/api'
import { BaseButton, IconBrandWhatsapp, PageSection } from '@encomendo/ui'
import { computed, useId } from 'vue'

import PaymentTag from '../../../components/PaymentTag.vue'
import { formatDate, formatMoney } from '../../../format'
import { paymentKindLabel } from '../../../paymentLabels'
import { chargeEventText, chargeStateView, contested, moneyAttempt, toRefund } from '../charges'

const props = withDefaults(defineProps<{
  charges: readonly OrderCharge[]
  timeZone?: string
  /** canCharge offers "Cobrar pelo Asaas": the order is open, something is due and the role may write orders. */
  canCharge: boolean
  /**
   * belowMinimum is set for a store page order whose saldo is under Asaas's
   * minimum: it can't be paid by hand either, so "Cobrar pelo Asaas" is off
   * and the sentence says why (ADR 0048, choice D). `canDiscount` adds the
   * way out, for the Dono and the Admin.
   */
  belowMinimum?: { balance: { cents: number; currency: string }; minimum: { cents: number; currency: string }; canDiscount: boolean } | null
  /** canCancel offers "Cancelar cobrança" on an open Cobrança. */
  canCancel: boolean
  /** canRefund offers "Devolver pelo Asaas" (the Dono). */
  canRefund: boolean
  busy: boolean
  /** notice is what the last action did ("Devolução pedida ao Asaas."); `error` is its refusal. */
  notice: string | null
  error: string | null
}>(), { timeZone: undefined, belowMinimum: null })

const emit = defineEmits<{
  charge: []
  sendLink: [chargeId: string]
  cancel: [chargeId: string]
  refund: [chargeId: string, attemptId: string]
}>()

const belowId = useId()
const discountId = useId()

const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)

const refunds = computed(() => toRefund(props.charges))
const contestations = computed(() => contested(props.charges))
/** showFee is true when the API sent the Taxa do Encomendo, so only for the owner. */
const showFee = computed(() => props.charges.some((charge) => charge.attempts.some((attempt) => attempt.fee !== undefined)))

/** renewId is the newest Cobrança when it expired: "Criar outra cobrança" is offered there only, so a list of old ones never repeats it. */
const renewId = computed(() => (props.charges[0]?.state === 'expired' ? props.charges[0].id : null))

function feeOf(charge: OrderCharge): string {
  const fee = moneyAttempt(charge)?.fee
  return fee === undefined ? '—' : money(fee)
}
</script>

<template>
  <PageSection
    class="charges"
    title="Cobranças"
    :level="3"
    aria-label="Cobranças"
  >
    <p
      v-if="notice"
      role="status"
      class="feedback"
    >
      {{ notice }}
    </p>
    <p
      v-if="error"
      role="alert"
      class="feedback error"
    >
      {{ error }}
    </p>
    <div
      v-for="item in refunds"
      :key="`refund-${item.charge.id}`"
      class="notice"
      role="status"
    >
      <p>Pagamento online de {{ money(item.attempt.amount) }} acima do que falta. Devolva pelo Asaas.</p>
      <BaseButton
        v-if="canRefund"
        :disabled="busy"
        :aria-label="`Devolver pelo Asaas o pagamento de ${money(item.attempt.amount)}`"
        @click="emit('refund', item.charge.id, item.attempt.id)"
      >
        Devolver pelo Asaas
      </BaseButton>
    </div>
    <p
      v-for="item in contestations"
      :key="`contested-${item.charge.id}`"
      class="notice"
      role="status"
    >
      O cliente contestou o pagamento de {{ money(item.amount) }} no cartão. O Asaas avisa o resultado.
    </p>

    <table
      v-if="charges.length > 0"
      class="enc-cards enc-cards--rows enc-cards--aside"
    >
      <caption class="enc-visually-hidden">
        Cobranças do pedido
      </caption>
      <thead>
        <tr>
          <th scope="col">
            Criada em
          </th>
          <th scope="col">
            O quê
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
            O que foi feito
          </th>
          <th
            v-if="showFee"
            scope="col"
            class="number"
          >
            Taxa do Encomendo
          </th>
          <th scope="col">
            Ações
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="charge in charges"
          :key="charge.id"
        >
          <td
            class="enc-cards__meta"
            data-label="Criada em"
          >
            {{ formatDate(charge.createdAt, timeZone) }}
          </td>
          <td
            class="enc-cards__title"
            data-label="O quê"
          >
            {{ paymentKindLabel(charge.kind) }}
          </td>
          <td
            class="number enc-number enc-cards__aside"
            data-label="Valor"
          >
            {{ money(charge.amount) }}
          </td>
          <td
            class="enc-cards__meta"
            data-label="Situação"
          >
            <PaymentTag
              :label="chargeStateView(charge.state).label"
              :icon="chargeStateView(charge.state).icon"
              :tone="chargeStateView(charge.state).tone"
            />
          </td>
          <td
            class="enc-cards__line"
            data-label="O que foi feito"
          >
            <ul
              v-if="charge.events.length > 0"
              class="events"
            >
              <li
                v-for="(event, index) in charge.events"
                :key="`${event.kind}-${event.at}-${index}`"
              >
                {{ chargeEventText(event) }}
              </li>
            </ul>
          </td>
          <td
            v-if="showFee"
            class="number enc-number enc-cards__meta"
            data-label="Taxa do Encomendo"
          >
            {{ feeOf(charge) }}
          </td>
          <td class="enc-cards__actions">
            <template v-if="canCancel && charge.state === 'open'">
              <BaseButton
                :disabled="busy"
                :aria-label="`Enviar pelo WhatsApp a cobrança de ${money(charge.amount)}`"
                @click="emit('sendLink', charge.id)"
              >
                <IconBrandWhatsapp
                  :size="18"
                  aria-hidden="true"
                />
                Enviar pelo WhatsApp
              </BaseButton>
              <BaseButton
                :disabled="busy"
                :aria-label="`Cancelar a cobrança de ${money(charge.amount)}`"
                @click="emit('cancel', charge.id)"
              >
                Cancelar cobrança
              </BaseButton>
            </template>
            <BaseButton
              v-else-if="canCharge && charge.id === renewId"
              :disabled="busy"
              @click="emit('charge')"
            >
              Criar outra cobrança
            </BaseButton>
          </td>
        </tr>
      </tbody>
    </table>

    <div
      v-if="canCharge"
      class="buttons"
    >
      <BaseButton
        :disabled="busy || belowMinimum !== null"
        :aria-describedby="belowMinimum ? (belowMinimum.canDiscount ? `${belowId} ${discountId}` : belowId) : undefined"
        @click="emit('charge')"
      >
        Cobrar pelo Asaas
      </BaseButton>
      <template v-if="belowMinimum">
        <p
          :id="belowId"
          class="below"
        >
          O saldo de {{ money(belowMinimum.balance) }} fica abaixo do mínimo para pagamento online ({{ money(belowMinimum.minimum) }}).
        </p>
        <p
          v-if="belowMinimum.canDiscount"
          :id="discountId"
          class="below"
        >
          Para fechar o pedido, dê esse valor como desconto em Alterar pedido.
        </p>
      </template>
    </div>
  </PageSection>
</template>

<style scoped>
.feedback {
  margin: 0;
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
.notice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  margin: 0;
  padding: var(--enc-space-2) var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.notice p {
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
.events {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  margin: 0;
  padding: 0;
  list-style: none;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
/* The sentence under a disabled "Cobrar pelo Asaas" takes its own line. */
.below {
  flex: 1 0 100%;
  margin: 0;
  color: var(--enc-ink-secondary);
}

@media (max-width: 640px) {
  .number {
    text-align: left;
  }
  table.enc-cards--rows tbody td.enc-cards__actions:empty {
    display: none;
  }
  .buttons {
    flex-direction: column;
  }
}
</style>
