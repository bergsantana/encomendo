<script setup lang="ts">
/**
 * BudgetDialog is "Mudar orçamento": "Novo orçamento por dia" with Meta's
 * minimum as the hint, "Salvar" and "Cancelar". Whether the amount is allowed
 * (the minimum, the 4 changes an hour) is the server's call; its refusal shows
 * above the field and the dialog stays open. The sheet's buttons stay at the
 * bottom on a phone.
 */
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { ref } from 'vue'

const props = defineProps<{
  /** initial is the budget now, as the field shows it ("25,00"). */
  initial: string
  /** minimumText is Meta's smallest daily budget as money, or null while unknown. */
  minimumText: string | null
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  save: [text: string]
  close: []
}>()

const text = ref(props.initial)
</script>

<template>
  <BaseDialog
    title="Mudar orçamento"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('save', text)"
    >
      <BaseInput
        v-model="text"
        label="Novo orçamento por dia (R$)"
        inputmode="decimal"
        :error="error"
        :hint="minimumText ? `Mínimo da Meta: ${minimumText} por dia.` : null"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          type="submit"
          variant="primary"
          :disabled="busy"
        >
          Salvar
        </BaseButton>
        <BaseButton @click="emit('close')">
          Cancelar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
