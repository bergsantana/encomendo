<script setup lang="ts">
/**
 * ShipmentConfirmDialog asks one question about a package before it is acted
 * on: "Cancelar a etiqueta?" or "Remover o código {código}?" (ADR 0038). The
 * question is the caller's words; "Voltar" keeps everything as it is, and the
 * API's refusal ("A etiqueta já foi postada e não pode ser cancelada.") stays
 * in the dialog because the sheet covers the page.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

defineProps<{
  title: string
  confirm: string
  busy: boolean
  error: string | null
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    :title="title"
    @close="emit('close')"
  >
    <div class="body">
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <slot />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          {{ confirm }}
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.body {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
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
