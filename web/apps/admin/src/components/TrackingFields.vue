<script setup lang="ts">
/**
 * TrackingFields are "Transportadora", "Nome da transportadora" (only with
 * "Outra") and "Código de rastreio": the three fields every place that types a
 * carrier's code shares (ADR 0038). Errors come keyed `carrier`, `carrierName`
 * and `code`. The sentence of what the fields are for is the caller's hint.
 */
import { BaseInput, BaseSelect } from '@encomendo/ui'

import { carrierChoices } from '../shippingLabels'
import { chooseCarrier, type TrackingDraft } from '../trackingForm'

defineProps<{
  /** hint is shown under "Código de rastreio". */
  hint?: string
  errors: Readonly<Record<string, string>>
}>()

const draft = defineModel<TrackingDraft>({ required: true })

const carrierOptions = [{ value: '', label: 'Escolha a transportadora' }, ...carrierChoices.map((choice) => ({ value: choice.value, label: choice.label }))]

function set(field: 'carrierName' | 'code', value: string): void {
  draft.value = { ...draft.value, [field]: value }
}
</script>

<template>
  <div class="fields">
    <BaseSelect
      :model-value="draft.carrier"
      label="Transportadora"
      :options="carrierOptions"
      :error="errors.carrier ?? null"
      @update:model-value="draft = { ...draft, carrier: chooseCarrier($event) }"
    />
    <BaseInput
      v-if="draft.carrier === 'other'"
      :model-value="draft.carrierName"
      label="Nome da transportadora"
      :error="errors.carrierName ?? null"
      @update:model-value="set('carrierName', $event)"
    />
    <BaseInput
      :model-value="draft.code"
      label="Código de rastreio"
      :hint="hint ?? null"
      autocapitalize="characters"
      :error="errors.code ?? null"
      @update:model-value="set('code', $event)"
    />
  </div>
</template>

<style scoped>
.fields {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
</style>
