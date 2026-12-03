<script setup lang="ts">
/**
 * PayerForm asks "Nome de quem paga" and "CPF de quem paga" before a Pix or a
 * card payment, and holds what the card step adds (the installments) in its
 * slot. The CPF goes only to Asaas, to generate the payment: this form keeps it
 * in memory while the client pays, and nothing writes it to a store, a storage
 * or a URL. The mask and the check-digit rule are a courtesy; the server and
 * Asaas decide.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { useId, useTemplateRef } from 'vue'

import { maskCpf, type PayerErrors } from './payer'

const name = defineModel<string>('name', { required: true })
const cpf = defineModel<string>('cpf', { required: true })

defineProps<{
  errors: PayerErrors
  submitLabel: string
  busy?: boolean
  /** hint sits under the buttons and describes the submit button, such as where the card is typed. */
  hint?: string
}>()

defineEmits<{ submit: []; back: [] }>()

const hintId = useId()
const nameField = useTemplateRef<{ focus: () => void }>('nameField')
const cpfField = useTemplateRef<{ focus: () => void }>('cpfField')

function maskInput(event: Event): void {
  const input = event.target as HTMLInputElement
  input.value = maskCpf(input.value)
  cpf.value = input.value
}

defineExpose({
  /** focusFirst moves the keyboard to the field to fix (the name first), or to the name when none is marked. */
  focusFirst: (errors?: PayerErrors): void => {
    if (errors?.name === undefined && errors?.cpf !== undefined) cpfField.value?.focus()
    else nameField.value?.focus()
  },
})
</script>

<template>
  <form
    class="payer"
    novalidate
    @submit.prevent="$emit('submit')"
  >
    <BaseInput
      ref="nameField"
      v-model="name"
      label="Nome de quem paga"
      autocomplete="name"
      :error="errors.name"
    />
    <BaseInput
      ref="cpfField"
      v-model="cpf"
      label="CPF de quem paga"
      inputmode="numeric"
      autocomplete="off"
      hint="O CPF vai só para o Asaas, para gerar o pagamento. O Encomendo não guarda."
      :error="errors.cpf"
      @input="maskInput"
    />
    <slot />
    <div class="payer__actions">
      <BaseButton
        variant="primary"
        type="submit"
        :disabled="busy"
        :aria-describedby="hint ? hintId : undefined"
      >
        {{ submitLabel }}
      </BaseButton>
      <BaseButton
        variant="quiet"
        @click="$emit('back')"
      >
        Voltar
      </BaseButton>
    </div>
    <p
      v-if="hint"
      :id="hintId"
      class="payer__hint"
    >
      {{ hint }}
    </p>
  </form>
</template>

<style scoped>
.payer {
  display: grid;
  gap: 12px;
}
.payer__hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.payer__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
