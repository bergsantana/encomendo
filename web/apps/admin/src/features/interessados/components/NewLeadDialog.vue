<script setup lang="ts">
/**
 * NewLeadDialog is "Novo interessado": a drawer (a full-screen sheet on the
 * phone) with "Nome", "WhatsApp", "E-mail" and "Observação" for a contact that
 * came by a direct, a message or the counter. When the store already has that
 * WhatsApp it says so and offers "Abrir interessado" for the one who has it.
 */
import type { Reference } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { reactive } from 'vue'

import AdTextArea from '../../anuncios/components/AdTextArea.vue'
import { emptyLeadDraft } from '../store'

defineProps<{
  saving: boolean
  /** formError is the message above the form; `fieldErrors` the ones next to the fields. */
  formError: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** taken is the Interessado that already has the WhatsApp typed. */
  taken: Reference | null
}>()

const emit = defineEmits<{
  save: [draft: ReturnType<typeof emptyLeadDraft>]
  cancel: []
  open: [leadId: string]
}>()

const draft = reactive(emptyLeadDraft())
</script>

<template>
  <BaseDialog
    title="Novo interessado"
    variant="drawer"
    @close="emit('cancel')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('save', draft)"
    >
      <div
        v-if="formError"
        class="alert"
        role="alert"
      >
        <p>{{ formError }}</p>
        <BaseButton
          v-if="taken"
          @click="emit('open', taken.id)"
        >
          Abrir interessado
        </BaseButton>
      </div>

      <BaseInput
        v-model="draft.name"
        label="Nome"
        autocomplete="off"
        :error="fieldErrors.name ?? null"
      />
      <BaseInput
        v-model="draft.phone"
        label="WhatsApp"
        hint="Com DDD, como (92) 99123-4567."
        inputmode="tel"
        autocomplete="off"
        :error="fieldErrors.phone ?? null"
      />
      <BaseInput
        v-model="draft.email"
        label="E-mail"
        type="email"
        autocomplete="off"
        :error="fieldErrors.email ?? null"
      />
      <AdTextArea
        v-model="draft.note"
        label="Observação"
        :limit="1000"
        :rows="3"
        hint="Como a pessoa chegou, por exemplo: direct do Instagram."
        :error="fieldErrors.note ?? null"
      />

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
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
