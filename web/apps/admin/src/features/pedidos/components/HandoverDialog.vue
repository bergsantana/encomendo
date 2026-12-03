<script setup lang="ts">
/**
 * HandoverDialog asks "Como o pedido foi entregue?" before the move to the
 * status that hands the order over: "Entrega" or "Retirada na loja". It
 * starts on how the order was planned. With "Entrega" it also takes the
 * optional "Transportadora" and "Código de rastreio" (ADR 0038): with a code
 * the client follows the delivery from the order's link. Left blank, nothing
 * is sent; typed, both are needed.
 */
import type { TrackingInput } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref } from 'vue'

import TrackingFields from '../../../components/TrackingFields.vue'
import { useForm } from '../../../composables/useForm'
import { emptyTracking, toTrackingInput, trackingChecks, type TrackingDraft } from '../../../trackingForm'
import type { Handover } from '../labels'

const props = defineProps<{
  /** status is the label of the status the order moves to. */
  status: string
  planned: Handover
  busy: boolean
  /** error is why the move was refused (a guard, a conflict), shown here because the sheet covers the page. */
  error: string | null
  /** fieldErrors are the API's messages for the carrier and code, by field. */
  fieldErrors: Readonly<Record<string, string>>
}>()

const emit = defineEmits<{
  confirm: [handover: Handover, shipment: TrackingInput | undefined]
  close: []
}>()

const chosen = ref<Handover>(props.planned)
const tracking = ref<TrackingDraft>(emptyTracking())
const local = useForm()

const errors = computed(() => ({ ...props.fieldErrors, ...local.fieldErrors.value }))
const message = computed(() => local.error.value ?? props.error)

async function confirm(): Promise<void> {
  // A pickup has no carrier: whatever was typed before switching is left behind.
  if (chosen.value === 'pickup') {
    emit('confirm', 'pickup', undefined)
    return
  }
  await local.attempt(trackingChecks(tracking.value, true), {}, async () => emit('confirm', 'delivery', toTrackingInput(tracking.value)))
}
</script>

<template>
  <BaseDialog
    title="Como o pedido foi entregue?"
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
      <fieldset>
        <legend class="enc-visually-hidden">
          Como o pedido foi entregue?
        </legend>
        <label class="enc-check">
          <input
            v-model="chosen"
            type="radio"
            name="how"
            value="delivery"
          >
          Entrega
        </label>
        <label class="enc-check">
          <input
            v-model="chosen"
            type="radio"
            name="how"
            value="pickup"
          >
          Retirada na loja
        </label>
      </fieldset>
      <TrackingFields
        v-if="chosen === 'delivery'"
        v-model="tracking"
        :errors="errors"
        hint="Opcional. Com o código, o cliente acompanha a entrega pelo link do pedido."
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Mover para {{ status }}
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
fieldset {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  border: 0;
}
.error {
  margin: 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
