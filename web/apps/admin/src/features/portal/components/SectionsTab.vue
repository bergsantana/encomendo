<script setup lang="ts">
/**
 * SectionsTab is "Seções": the switches "Kits prontos", "Monte o seu" and
 * "Acompanhar pedido", each with its hint, and "Filtro da página", the field
 * of the store's items the client chooses first ("Serve em"). At least one of
 * the first two stays on. The niche words in the hints are the store's.
 */
import type { Attribute, StoreWords } from '@encomendo/api'
import { BaseButton, BaseSelect } from '@encomendo/ui'
import { computed, useId } from 'vue'

import type { Issues, SectionsDraft } from '../form'

const props = defineProps<{
  attributes: readonly Attribute[]
  words: StoreWords
  issues: Issues
  busy: boolean
}>()

const model = defineModel<SectionsDraft>({ required: true })

const emit = defineEmits<{
  save: []
}>()

const prefix = useId()

const filterOptions = computed(() => [{ value: '', label: 'Nenhum' }, ...props.attributes.map((attribute) => ({ value: attribute.id, label: attribute.name }))])
const filterName = computed(() => props.attributes.find((attribute) => attribute.id === model.value.filterAttributeId)?.name)

const switches = computed<{ key: 'kits' | 'build' | 'tracking'; label: string; hint: string }[]>(() => [
  { key: 'kits', label: 'Kits prontos', hint: 'Kits montados por você, com preço fechado.' },
  { key: 'build', label: 'Monte o seu', hint: `O cliente escolhe ${props.words.item} por ${props.words.item}.` },
  { key: 'tracking', label: 'Acompanhar pedido', hint: 'Campo para o cliente abrir o pedido pelo link.' },
])

function toggle(key: 'kits' | 'build' | 'tracking', event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  model.value = { ...model.value, [key]: event.target.checked }
}

function pick(value: string): void {
  model.value = { ...model.value, filterAttributeId: value }
}
</script>

<template>
  <form
    class="tab"
    aria-label="Seções"
    novalidate
    @submit.prevent="emit('save')"
  >
    <div
      v-for="entry in switches"
      :key="entry.key"
      class="switch"
    >
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model[entry.key]"
          :aria-describedby="`${prefix}-${entry.key}`"
          @change="toggle(entry.key, $event)"
        >
        {{ entry.label }}
      </label>
      <p
        :id="`${prefix}-${entry.key}`"
        class="hint"
      >
        {{ entry.hint }}
      </p>
    </div>
    <p
      v-if="issues.sections"
      role="alert"
      class="error"
    >
      {{ issues.sections }}
    </p>

    <BaseSelect
      :model-value="model.filterAttributeId"
      label="Filtro da página"
      :options="filterOptions"
      :error="issues.filterAttributeId ?? null"
      @update:model-value="pick"
    />
    <p
      v-if="filterName"
      class="hint"
    >
      O cliente escolhe primeiro: {{ filterName }}.
    </p>

    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: 480px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.switch .hint {
  padding-left: 24px;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
}

@media (max-width: 640px) {
  .switch .hint {
    padding-left: 32px;
  }
}
</style>
