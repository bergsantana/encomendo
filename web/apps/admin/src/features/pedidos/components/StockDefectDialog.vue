<script setup lang="ts">
/**
 * StockDefectDialog is "Com defeito" on an item reserved from stock: "O que
 * houve?" (required, "Conte o que houve com {item}.") and "Registrar defeito".
 * One unit leaves the stock with the note; the screen then says whether
 * another unit was reserved or the item went to Compras. A sheet on the phone,
 * with "Voltar" in the sticky footer.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref, useId } from 'vue'

import { defectNoteMessage } from '../labels'

const props = defineProps<{
  /** name is the item the defect is about. */
  name: string
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  submit: [note: string]
  close: []
}>()

const note = ref('')
const missing = ref(false)
const noteId = useId()

function submit(): void {
  missing.value = note.value.trim() === ''
  if (!missing.value) emit('submit', note.value.trim())
}
</script>

<template>
  <BaseDialog
    title="Com defeito"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="submit"
    >
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <p class="subject">
        <strong>{{ props.name }}</strong>
      </p>
      <div class="field">
        <label :for="noteId">O que houve?</label>
        <textarea
          :id="noteId"
          v-model="note"
          rows="3"
          maxlength="500"
          :aria-invalid="missing ? 'true' : undefined"
          :aria-describedby="missing ? `${noteId}-error` : undefined"
        />
        <p
          v-if="missing"
          :id="`${noteId}-error`"
          role="alert"
          class="error"
        >
          {{ defectNoteMessage(props.name) }}
        </p>
      </div>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Registrar defeito
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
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
.field label {
  font-weight: 600;
}
textarea {
  padding: 6px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
textarea[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}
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
