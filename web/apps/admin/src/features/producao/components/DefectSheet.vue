<script setup lang="ts">
/**
 * DefectSheet is "Com defeito" at the last stage: "O que houve?" (required)
 * and "Voltar para {primeira etapa}", which sends the job back to the first
 * stage. A refusal of the move shows above the field. A full-screen sheet on
 * the phone.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref, useId } from 'vue'

import type { Problem } from '../store'

defineProps<{
  /** name is the item the defect is about. */
  name: string
  /** first is the stage the job goes back to. */
  first: string
  noteError: string | null
  problem: Problem | null
  busy: boolean
}>()

const emit = defineEmits<{
  submit: [note: string]
  reload: []
  close: []
}>()

const note = ref('')
const noteId = useId()
</script>

<template>
  <BaseDialog
    title="Com defeito"
    variant="drawer"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('submit', note)"
    >
      <div
        v-if="problem"
        class="alert"
      >
        <p role="alert">
          {{ problem.text }}
        </p>
        <BaseButton
          v-if="problem.stale"
          @click="emit('reload')"
        >
          Recarregar
        </BaseButton>
      </div>
      <p class="subject">
        <strong>{{ name }}</strong>
      </p>
      <div class="field">
        <label :for="noteId">O que houve?</label>
        <textarea
          :id="noteId"
          v-model="note"
          rows="4"
          maxlength="500"
          :aria-invalid="noteError ? 'true' : undefined"
          :aria-describedby="noteError ? `${noteId}-error` : undefined"
        />
        <p
          v-if="noteError"
          :id="`${noteId}-error`"
          role="alert"
          class="error"
        >
          {{ noteError }}
        </p>
      </div>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Voltar para {{ first }}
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
  gap: 16px;
}
p {
  margin: 0;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
label {
  font-weight: 600;
}
textarea {
  box-sizing: border-box;
  width: 100%;
  padding: 8px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
textarea[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.alert p,
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
