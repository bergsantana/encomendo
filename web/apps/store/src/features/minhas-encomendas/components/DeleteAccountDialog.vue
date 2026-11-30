<script setup lang="ts">
/**
 * DeleteAccountDialog confirms "Excluir minha conta". The keyboard lands on
 * "Cancelar", not on the button that cannot be undone, so a stray Enter
 * changes nothing. A refusal stays inside the dialog.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { nextTick, onMounted, useTemplateRef } from 'vue'

defineProps<{
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()

const cancel = useTemplateRef('cancel')

// BaseDialog moves the keyboard to the dialog itself one tick after it mounts; this runs after it.
onMounted(async () => {
  await nextTick()
  const button: unknown = cancel.value?.$el
  if (button instanceof HTMLElement) button.focus()
})
</script>

<template>
  <BaseDialog
    title="Excluir sua conta?"
    @close="emit('close')"
  >
    <div class="form">
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p>Suas encomendas saem desta lista, mas continuam nas lojas. Os links de acompanhamento que você recebeu continuam funcionando. Isso não pode ser desfeito.</p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Excluir conta
        </BaseButton>
        <BaseButton
          ref="cancel"
          @click="emit('close')"
        >
          Cancelar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.form {
  display: grid;
  gap: 16px;
}
p {
  margin: 0;
}
[role='alert'] {
  color: var(--enc-danger-text, var(--enc-ink));
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
