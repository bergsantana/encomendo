<script setup lang="ts">
/**
 * ChargeDialog is "Cobrar pelo Asaas": "O que cobrar" with "Sinal: {valor}"
 * (what is still owed of the deposit) and "Saldo: {valor}", the hint "O link
 * vale por 3 dias." and "Criar cobrança". When the amount is below the online
 * minimum (the Cobranças list carries it for every role) the button is
 * disabled with "Pagamentos online a partir de R$ {mínimo}.". After the
 * Cobrança is made the dialog says "Cobrança criada." and offers "Enviar pelo
 * WhatsApp", which sends the client the message that asks to pay it.
 * The amounts are the order's, as the API sent them. A sheet on the phone.
 */
import type { Order } from '@encomendo/api'
import { BaseButton, BaseDialog, IconBrandWhatsapp } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { formatMoney } from '../../../format'
import type { PaymentKind } from '../../../paymentLabels'

const props = defineProps<{
  order: Order
  /** minimum is the least an online payment may be, as the Cobranças list sent it (null before it is read). */
  minimum: { cents: number; currency: string } | null
  error: string | null
  busy: boolean
  /** created says the Cobrança was made: the dialog then offers the message to the client. */
  created: boolean
}>()

const emit = defineEmits<{
  submit: [kind: PaymentKind]
  whatsapp: []
  close: []
}>()

const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)

/** choices are what can be charged: the sinal still owed, and the saldo; only an amount above zero is offered. */
const choices = computed(() => {
  const list: { kind: PaymentKind; label: string; cents: number }[] = []
  if (props.order.depositOwed.cents > 0) list.push({ kind: 'deposit', label: `Sinal: ${money(props.order.depositOwed)}`, cents: props.order.depositOwed.cents })
  if (props.order.balanceDue.cents > 0) list.push({ kind: 'balance', label: `Saldo: ${money(props.order.balanceDue)}`, cents: props.order.balanceDue.cents })
  return list
})

const kind = ref<PaymentKind>(choices.value[0]?.kind ?? 'balance')
const name = useId()
const hintId = useId()
const chosen = computed(() => choices.value.find((choice) => choice.kind === kind.value))
const belowMinimum = computed(() => props.minimum !== null && chosen.value !== undefined && chosen.value.cents < props.minimum.cents)
</script>

<template>
  <BaseDialog
    title="Cobrar pelo Asaas"
    @close="emit('close')"
  >
    <div
      v-if="created"
      class="form"
    >
      <p role="status">
        Cobrança criada.
      </p>
      <p class="hint">
        O cliente paga por Pix ou cartão no link de acompanhamento do pedido.
      </p>
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('whatsapp')"
        >
          <IconBrandWhatsapp
            :size="18"
            aria-hidden="true"
          />
          Enviar pelo WhatsApp
        </BaseButton>
        <BaseButton @click="emit('close')">
          Fechar
        </BaseButton>
      </div>
    </div>

    <form
      v-else
      class="form"
      novalidate
      @submit.prevent="emit('submit', kind)"
    >
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <fieldset>
        <legend>O que cobrar</legend>
        <label
          v-for="choice in choices"
          :key="choice.kind"
          class="enc-check"
        >
          <input
            v-model="kind"
            type="radio"
            :name="name"
            :value="choice.kind"
            :aria-describedby="hintId"
          >
          {{ choice.label }}
        </label>
      </fieldset>
      <p
        :id="hintId"
        class="hint"
      >
        O link vale por 3 dias.
      </p>
      <p
        v-if="belowMinimum && minimum"
        role="status"
        class="error"
      >
        Pagamentos online a partir de {{ money(minimum) }}.
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy || belowMinimum || chosen === undefined"
        >
          Criar cobrança
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
legend {
  margin-bottom: var(--enc-space-2);
  padding: 0;
  font-weight: 600;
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
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
