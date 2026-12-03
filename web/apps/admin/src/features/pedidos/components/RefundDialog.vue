<script setup lang="ts">
/**
 * RefundDialog is "Devolver pelo Asaas" (the Dono): "Valor" filled with the
 * order's "Valor a devolver" when it has one, else the whole payment, with the
 * hint "Até R$ {máximo}.". A line says whether it is a total refund ("o
 * pagamento é anulado quando o Asaas confirmar") or a partial one ("o
 * pagamento passa a contar R$ {restante}"). A card in installments goes back
 * whole: "Valor" is fixed, with "Cartão parcelado: só devolução total." The
 * refund only asks Asaas; the order's payment changes when Asaas confirms.
 * The amount is typed as text and becomes cents only when sent.
 */
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { centsToText, formatMoney, parseCents } from '../../../format'

const props = defineProps<{
  /** max is the most that can go back, as the API serves it for the attempt (`refundable`); for a card in installments it is the fixed amount. */
  max: { cents: number; currency: string }
  /** suggested is the order's "Valor a devolver", or null when it has none. */
  suggested: { cents: number; currency: string } | null
  /** wholeOnly is a card in installments: only a total refund. */
  wholeOnly: boolean
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  /** submit sends the amount in cents, or null for the whole payment. */
  submit: [amountCents: number | null]
  close: []
}>()

const money = (cents: number) => formatMoney(cents, props.max.currency)

const start = props.suggested !== null && props.suggested.cents > 0 && props.suggested.cents <= props.max.cents ? props.suggested.cents : props.max.cents
const amount = ref(centsToText(props.wholeOnly ? props.max.cents : start))
const amountError = ref<string | null>(null)

/** typed is the amount in cents, or null while the text is not an amount above zero. */
const typed = computed(() => {
  const cents = parseCents(amount.value)
  return cents !== null && cents > 0 ? cents : null
})
const isTotal = computed(() => props.wholeOnly || typed.value === props.max.cents)
/** left is what the payment counts after a partial refund: integer cents, shown only. */
const left = computed(() => (typed.value === null || typed.value >= props.max.cents ? null : props.max.cents - typed.value))

function submit(): void {
  if (props.wholeOnly) {
    emit('submit', null)
    return
  }
  const cents = parseCents(amount.value)
  if (cents === null || cents <= 0) {
    amountError.value = 'Informe um valor maior que zero.'
    return
  }
  if (cents > props.max.cents) {
    amountError.value = `O valor passa do que pode ser devolvido (${money(props.max.cents)}).`
    return
  }
  amountError.value = null
  // The whole payment is asked as "everything it still holds", which Asaas's own total is the authority on.
  emit('submit', cents === props.max.cents ? null : cents)
}
</script>

<template>
  <BaseDialog
    title="Devolver pelo Asaas"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="submit"
    >
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <BaseInput
        v-model="amount"
        label="Valor"
        inputmode="decimal"
        :disabled="wholeOnly"
        :hint="wholeOnly ? 'Cartão parcelado: só devolução total.' : `Até ${money(max.cents)}.`"
        :error="amountError"
      />
      <p
        v-if="typed !== null || wholeOnly"
        class="hint"
      >
        <template v-if="isTotal">
          Devolução total: o pagamento é anulado quando o Asaas confirmar.
        </template>
        <template v-else-if="left !== null">
          Devolução parcial: o pagamento passa a contar {{ money(left) }}.
        </template>
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Devolver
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
  gap: 16px;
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
  gap: 8px;
}
</style>
