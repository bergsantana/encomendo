<script setup lang="ts">
/**
 * CancelChargeDialog confirms "Cancelar cobrança": "Cancelar a cobrança de
 * {valor}? O link para de funcionar." The pending Pix codes and card payments
 * are cancelled at Asaas first, so Asaas being down shows its sentence here.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

defineProps<{
  /** amount is the Cobrança's amount, already written as money. */
  amount: string
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    title="Cancelar cobrança?"
    @close="emit('close')"
  >
    <div class="form">
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p>Cancelar a cobrança de {{ amount }}? O link para de funcionar.</p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Cancelar cobrança
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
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
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
