<script setup lang="ts">
/**
 * ConfirmDialog asks one question before something that cannot be undone:
 * "Encerrar o anúncio?" or "Excluir este rascunho?". The sentence says what
 * happens; the main button repeats the action and "Voltar" leaves. A full-screen
 * sheet on a phone, whose buttons stay at the bottom.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

defineProps<{
  title: string
  message: string
  confirm: string
  busy: boolean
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
    <p>{{ message }}</p>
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
  </BaseDialog>
</template>

<style scoped>
p {
  margin: 0 0 var(--enc-space-4);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
