<script setup lang="ts">
/**
 * TrackingCodeDialog types a carrier's "Código de rastreio": "Informar código
 * de rastreio" on a delivery order, and "Código de rastreio do fornecedor" on
 * a pedido de compra (ADR 0038). The three fields, "Salvar" and "Cancelar".
 * The checks run here first, in the design document's words; the caller sends
 * the code and keeps the refusal of the API in `error` and `fieldErrors`.
 */
import type { TrackingInput, TrackingRef } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { useForm } from '../composables/useForm'
import { toTrackingInput, trackingChecks, type TrackingDraft, trackingDraftOf } from '../trackingForm'
import TrackingFields from './TrackingFields.vue'

const props = defineProps<{
  title: string
  /** current is the code being changed, if any. */
  current?: TrackingRef
  hint?: string
  busy: boolean
  /** error is the refusal of the call, shown in the dialog because the sheet covers the page. */
  error: string | null
  /** fieldErrors are the API's messages by field (`carrier`, `carrierName`, `code`). */
  fieldErrors: Readonly<Record<string, string>>
}>()

const emit = defineEmits<{
  submit: [tracking: TrackingInput]
  close: []
}>()

const draft = ref<TrackingDraft>(trackingDraftOf(props.current))
const local = useForm()

const errors = computed(() => ({ ...props.fieldErrors, ...local.fieldErrors.value }))
const message = computed(() => local.error.value ?? props.error)

async function save(): Promise<void> {
  await local.attempt(trackingChecks(draft.value, false), {}, async () => {
    const tracking = toTrackingInput(draft.value)
    if (tracking !== undefined) emit('submit', tracking)
  })
}
</script>

<template>
  <BaseDialog
    :title="title"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="save"
    >
      <p
        v-if="message"
        role="alert"
        class="error"
      >
        {{ message }}
      </p>
      <TrackingFields
        v-model="draft"
        :errors="errors"
        :hint="hint"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Salvar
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
  gap: var(--enc-space-4);
}
.error {
  margin: 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
