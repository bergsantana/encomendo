<script setup lang="ts">
/**
 * PayInvoiceDialog is "Pagar no cartão em até 12x" for an open invoice of a
 * yearly plan (ADR 0049, Q2): "Em quantas vezes?", one line per count, from the
 * backend, each with the installment, the total and, from 2x, the "Acréscimo do
 * cartão" the Dono pays. Counts whose installment would be under R$ 5,00 are
 * not in the list the backend sends. "Pagar em {n}x" opens Asaas's card page in
 * a new tab. The client never sends an amount, and the hint never says "sem
 * juros". A sheet on the phone.
 */
import type { BillingInstallmentLine } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref, useId, watch } from 'vue'

import { money } from './labels'

const props = defineProps<{
  lines: readonly BillingInstallmentLine[]
  loading: boolean
  /** error is why the lines or the payment could not be made. */
  error: string | null
  paying: boolean
}>()

const emit = defineEmits<{
  pay: [installments: number]
  close: []
}>()

const group = useId()
const chosen = ref(1)

// The first count the backend offers stands chosen until the Dono picks another.
watch(
  () => props.lines,
  (lines) => {
    if (!lines.some((line) => line.installments === chosen.value)) chosen.value = lines[0]?.installments ?? 1
  },
  { immediate: true },
)

function describe(line: BillingInstallmentLine): string {
  const each = `${line.installments}x de ${money(line.installmentCents)}`
  return line.installments === 1 ? `${each} (sem acréscimo)` : `${each} (total ${money(line.totalCents)})`
}
</script>

<template>
  <BaseDialog
    title="Em quantas vezes?"
    @close="emit('close')"
  >
    <div class="times">
      <p
        v-if="loading"
        role="status"
        class="muted"
      >
        Carregando as parcelas…
      </p>
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <fieldset
        v-if="lines.length > 0"
        class="lines"
      >
        <legend class="enc-visually-hidden">
          Número de parcelas
        </legend>
        <label
          v-for="line in lines"
          :key="line.installments"
          class="enc-check"
        >
          <input
            v-model="chosen"
            type="radio"
            :name="group"
            :value="line.installments"
          >
          <span>
            {{ describe(line) }}
            <span
              v-if="line.installments > 1"
              class="surcharge"
            > · Acréscimo do cartão: {{ money(line.surchargeCents) }}</span>
          </span>
        </label>
      </fieldset>
      <p class="muted">
        O parcelamento tem acréscimo do cartão, cobrado pelo Asaas. Pix, boleto e cartão à vista não têm acréscimo.
      </p>
      <p
        v-if="paying"
        role="status"
      >
        Abrindo a página do Asaas…
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="paying || lines.length === 0"
          @click="emit('pay', chosen)"
        >
          Pagar em {{ chosen }}x
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.times {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.lines {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.surcharge {
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
