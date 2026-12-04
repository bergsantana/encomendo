<script setup lang="ts">
/**
 * NoteDialog is "Adicionar observação": a text box and "Adicionar". A note is
 * never changed or removed afterwards, so the sheet says nothing about editing.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref } from 'vue'

import AdTextArea from '../../anuncios/components/AdTextArea.vue'

defineProps<{
  saving: boolean
  formError: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** conflict offers "Recarregar": the Interessado's data were erased meanwhile. */
  conflict: boolean
}>()

const emit = defineEmits<{
  save: [text: string]
  cancel: []
  reload: []
}>()

const text = ref('')
</script>

<template>
  <BaseDialog
    title="Adicionar observação"
    variant="drawer"
    @close="emit('cancel')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('save', text)"
    >
      <div
        v-if="formError && !fieldErrors.text"
        class="alert"
        role="alert"
      >
        <p>{{ formError }}</p>
        <BaseButton
          v-if="conflict"
          @click="emit('reload')"
        >
          Recarregar
        </BaseButton>
      </div>
      <AdTextArea
        v-model="text"
        label="Observação"
        :limit="1000"
        :rows="4"
        :error="fieldErrors.text ?? null"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Adicionar
        </BaseButton>
        <BaseButton @click="emit('cancel')">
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
p {
  margin: 0;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
