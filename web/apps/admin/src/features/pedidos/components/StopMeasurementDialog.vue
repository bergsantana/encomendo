<script setup lang="ts">
/**
 * StopMeasurementDialog confirms "Parar a medição" (`order:write`, ADR 0043,
 * phase 4). A client who accepted the measuring at Finalizar and later asks the
 * store to stop: nothing more of the order goes to Meta, and it stops counting
 * in the ad's results. What Meta already has stays with Meta.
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
    title="Parar a medição?"
    @close="emit('close')"
  >
    <div class="form">
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p>Parar a medição deste pedido? Nada mais deste pedido vai para a Meta, e ele deixa de contar nos resultados do anúncio. O que já foi enviado fica com a Meta.</p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Parar a medição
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
