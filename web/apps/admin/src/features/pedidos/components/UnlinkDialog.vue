<script setup lang="ts">
/**
 * UnlinkDialog confirms "Desvincular da conta do cliente" (Dono and Admin):
 * the order leaves the client's Minhas encomendas and its tracking link
 * changes, so whoever has the old link can no longer open the order.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

defineProps<{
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
    title="Desvincular?"
    @close="emit('close')"
  >
    <div class="form">
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p>O pedido sai de Minhas encomendas do cliente, e o link do pedido muda: quem tinha o link antigo não consegue mais abrir o pedido.</p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Desvincular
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
