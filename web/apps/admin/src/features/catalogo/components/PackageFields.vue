<script setup lang="ts">
/**
 * PackageFields is "Peso e medidas" of an item or a kit (ADR 0038): the
 * weight in grams and the box in cm, all four or none. The carrier quote
 * needs it; a product without it is left out of Melhor Envio's quote. On a
 * kit the group is optional in a second way: blank, the kit is quoted as its
 * items, and filled it ships as one box.
 */
import { useId } from 'vue'

import { BaseInput } from '@encomendo/ui'

import type { PackageDraft } from '../packageForm'

const props = defineProps<{
  /** hint is the sentence under the legend; the item's and the kit's differ. */
  hint: string
  /** extraHint is a second sentence, used by the kit: "Preencha só se o kit vai numa caixa só." */
  extraHint?: string
  /** errors are the messages next to the fields: `package` (the group) and `package.weight`, `.height`, `.width`, `.length`. */
  errors: Readonly<Record<string, string>>
}>()

const draft = defineModel<PackageDraft>({ required: true })

const hintId = useId()
const groupErrorId = useId()

function update(field: keyof PackageDraft, value: string): void {
  draft.value = { ...draft.value, [field]: value }
}
</script>

<template>
  <fieldset
    class="group"
    :aria-describedby="`${hintId}${props.errors.package ? ` ${groupErrorId}` : ''}`"
  >
    <legend>Peso e medidas</legend>
    <p
      :id="hintId"
      class="hint"
    >
      {{ hint }} {{ extraHint }}
    </p>
    <p
      v-if="errors.package"
      :id="groupErrorId"
      class="error"
      role="alert"
    >
      {{ errors.package }}
    </p>
    <div class="grid">
      <BaseInput
        :model-value="draft.weight"
        label="Peso (g)"
        inputmode="numeric"
        :error="errors['package.weight'] ?? null"
        @update:model-value="(value) => update('weight', value)"
      />
      <BaseInput
        :model-value="draft.height"
        label="Altura (cm)"
        inputmode="numeric"
        :error="errors['package.height'] ?? null"
        @update:model-value="(value) => update('height', value)"
      />
      <BaseInput
        :model-value="draft.width"
        label="Largura (cm)"
        inputmode="numeric"
        :error="errors['package.width'] ?? null"
        @update:model-value="(value) => update('width', value)"
      />
      <BaseInput
        :model-value="draft.length"
        label="Comprimento (cm)"
        inputmode="numeric"
        :error="errors['package.length'] ?? null"
        @update:model-value="(value) => update('length', value)"
      />
    </div>
  </fieldset>
</template>

<style scoped>
.group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
/* The legend is the heading of its FormGroup, at the size of the group titles. */
legend {
  padding: 0;
  margin-bottom: var(--enc-space-3);
  font-size: 16px;
  font-weight: 600;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--enc-space-3);
}
</style>
