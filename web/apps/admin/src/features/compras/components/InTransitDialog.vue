<script setup lang="ts">
/**
 * InTransitDialog asks "Marcar o pedido de compra C-0012 como em trânsito?"
 * and takes, optionally, the supplier's "Transportadora" and "Código de
 * rastreio" (ADR 0038). Left blank, only the move is made; typed, both are
 * needed. The code is for the team to follow the parcel: it never fills
 * "Previsto", which only "Informar prazo" does, and a client never sees it.
 */
import type { TrackingInput } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref } from 'vue'

import TrackingFields from '../../../components/TrackingFields.vue'
import { useForm } from '../../../composables/useForm'
import { emptyTracking, toTrackingInput, trackingChecks, type TrackingDraft } from '../../../trackingForm'

const props = defineProps<{
  /** number is the pedido de compra's, such as "C-0012". */
  number: string
  busy: boolean
  /** error is the refusal of the move, shown here because the sheet covers the page. */
  error: string | null
  /** fieldErrors are the API's messages for the carrier and code, by field. */
  fieldErrors: Readonly<Record<string, string>>
}>()

const emit = defineEmits<{
  confirm: [tracking: TrackingInput | undefined]
  close: []
}>()

const tracking = ref<TrackingDraft>(emptyTracking())
const local = useForm()

const errors = computed(() => ({ ...props.fieldErrors, ...local.fieldErrors.value }))
const message = computed(() => local.error.value ?? props.error)

async function confirm(): Promise<void> {
  await local.attempt(trackingChecks(tracking.value, true), {}, async () => emit('confirm', toTrackingInput(tracking.value)))
}
</script>

<template>
  <BaseDialog
    title="Marcar como em trânsito"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="confirm"
    >
      <p
        v-if="message"
        role="alert"
        class="error"
      >
        {{ message }}
      </p>
      <p class="question">
        Marcar o pedido de compra {{ number }} como em trânsito?
      </p>
      <TrackingFields
        v-model="tracking"
        :errors="errors"
        hint="Opcional. Se o fornecedor mandou o código, guarde aqui para acompanhar. O prazo continua sendo o que o fornecedor informou."
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Marcar como em trânsito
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
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
.question {
  font-weight: 600;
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
