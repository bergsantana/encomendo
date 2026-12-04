<script setup lang="ts">
/**
 * EditLeadDialog is "Corrigir dados": the Interessado's name and e-mail, which
 * the person may ask the store to correct (LGPD, art. 18). The WhatsApp is the
 * Interessado's identity in the store and never changes here; the sheet says so.
 * An empty e-mail removes it.
 */
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { reactive } from 'vue'

const props = defineProps<{
  name: string
  email: string
  saving: boolean
  formError: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** conflict offers "Recarregar" beside the message: someone saved first. */
  conflict: boolean
}>()

const emit = defineEmits<{
  save: [name: string, email: string]
  cancel: []
  reload: []
}>()

const draft = reactive({ name: props.name, email: props.email })
</script>

<template>
  <BaseDialog
    title="Corrigir dados"
    variant="drawer"
    @close="emit('cancel')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('save', draft.name, draft.email)"
    >
      <div
        v-if="formError"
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
      <BaseInput
        v-model="draft.name"
        label="Nome"
        autocomplete="off"
        :error="fieldErrors.name ?? null"
      />
      <BaseInput
        v-model="draft.email"
        label="E-mail"
        type="email"
        autocomplete="off"
        :error="fieldErrors.email ?? null"
      />
      <p class="hint">
        O WhatsApp não muda. Para outro número, cadastre um novo interessado.
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Salvar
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
.hint {
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
