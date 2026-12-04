<script setup lang="ts">
/**
 * DocumentField asks for the client's CPF or CNPJ (ADR 0042): a choice of two
 * ("CPF", "CNPJ"), then the field of the chosen one, masked as it is typed.
 * The model is the kind and the characters as typed; `documentInput` turns it
 * into what the API takes and `documentError` into the message to pass back
 * as `error`. The check only saves a round trip: the server decides.
 */
import { computed, useId, useTemplateRef } from 'vue'

import { type DocumentDraft, type DocumentKind, documentKindName, maskDocument } from '../document'
import BaseInput from './BaseInput.vue'

const props = withDefaults(
  defineProps<{
    /** legend names the pair of choices, "CPF ou CNPJ" unless a screen words it otherwise. */
    legend?: string
    /** error is the pt-BR message under the field; it marks the field invalid. */
    error?: string | null
    /** hint is help that stays under the field. */
    hint?: string | null
  }>(),
  { legend: 'CPF ou CNPJ', error: null, hint: null },
)

const model = defineModel<DocumentDraft>({ required: true })

const kinds: DocumentKind[] = ['cpf', 'cnpj']
const group = useId()
const field = useTemplateRef<{ focus: () => void }>('field')
const label = computed(() => documentKindName(model.value.kind))

function choose(kind: DocumentKind): void {
  if (kind === model.value.kind) return
  model.value = { kind, value: maskDocument(kind, model.value.value) }
}

function type(text: string): void {
  model.value = { kind: model.value.kind, value: maskDocument(model.value.kind, text) }
}

// The mask is written into the input itself: when a typed character is refused the masked text equals the model, so Vue would leave the refused character on screen.
function maskInput(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  event.target.value = maskDocument(model.value.kind, event.target.value)
}

defineExpose({
  /** focus moves the keyboard to the field, e.g. when a failed submit asks to fix it. */
  focus: (): void => field.value?.focus(),
})
</script>

<template>
  <fieldset class="enc-document">
    <legend class="enc-document__legend">
      {{ props.legend }}
    </legend>
    <div class="enc-document__kinds">
      <label
        v-for="kind in kinds"
        :key="kind"
        class="enc-check"
      >
        <input
          type="radio"
          :name="group"
          :value="kind"
          :checked="model.kind === kind"
          @change="choose(kind)"
        >
        {{ documentKindName(kind) }}
      </label>
    </div>
    <BaseInput
      ref="field"
      :model-value="model.value"
      :label="label"
      :inputmode="model.kind === 'cpf' ? 'numeric' : 'text'"
      :autocapitalize="model.kind === 'cnpj' ? 'characters' : 'off'"
      autocomplete="off"
      :error="props.error"
      :hint="props.hint"
      @update:model-value="type"
      @input="maskInput"
    />
  </fieldset>
</template>

<style scoped>
.enc-document {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2, 8px);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.enc-document__legend {
  padding: 0;
  font-weight: 600;
}
.enc-document__kinds {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2, 8px) var(--enc-space-4, 16px);
}
</style>
