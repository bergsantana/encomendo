<script setup lang="ts">
/**
 * ConfirmDialog asks before a change that reaches the store's clients:
 * "Usar o modelo…?", "Publicar a página da loja?" and "Tirar a página do
 * ar?". The question is the dialog's name; the slot says what follows; the
 * confirm button says what it does and "Voltar" leaves. A sheet on the phone,
 * with both buttons in the sticky footer.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

defineProps<{
  /** title is the question, also the dialog's accessible name. */
  title: string
  /** confirm is the main button's words, such as "Publicar". */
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
    <div class="body">
      <p>
        <slot />
      </p>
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
  gap: 16px;
}
p {
  margin: 0;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
