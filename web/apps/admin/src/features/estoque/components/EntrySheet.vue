<script setup lang="ts">
/**
 * EntrySheet is "Entrada": the item (searched among the catalog's Estoque
 * items), one required choice for each of its options that split the stock,
 * "Quantidade", "Observação" and "Registrar entrada". Opened from a row it
 * starts on that item and its choices. A full-screen sheet on the phone.
 */
import { BaseButton, BaseDialog, BaseInput, BaseSelect } from '@encomendo/ui'
import { ref, watch } from 'vue'

import type { EntryDraft, EntryTarget } from '../store'
import SheetAlert from './SheetAlert.vue'

const props = defineProps<{
  /** candidates are the catalog's Estoque items that match the search. */
  candidates: readonly { id: string; name: string }[]
  searching: boolean
  /** searchError is why the catalog could not be read. */
  searchError: string | null
  /** target is the item picked; null while the person is still searching. */
  target: EntryTarget | null
  targetLoading: boolean
  /** preset is true when a row's "Entrada" opened the sheet on its item, so the item is not changed here. */
  preset: boolean
  /** presetChoiceIds are the choices a row's "Entrada" starts with. */
  presetChoiceIds: readonly string[]
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  conflict: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  search: [text: string]
  pick: [catalogItemId: string]
  change: []
  submit: [draft: EntryDraft]
  reload: []
  close: []
}>()

const text = ref('')
const picked = ref<Record<string, string>>({})
const quantity = ref('')
const note = ref('')
let timer: ReturnType<typeof setTimeout> | undefined

// A new item starts with no choices, except the ones a row's "Entrada" brings.
watch(
  () => props.target,
  (target) => {
    const start: Record<string, string> = {}
    for (const option of target?.options ?? []) {
      const known = option.choices.find((choice) => props.presetChoiceIds.includes(choice.id))
      if (known !== undefined) start[option.optionId] = known.id
    }
    picked.value = start
  },
  { immediate: true },
)

function typed(value: string): void {
  text.value = value
  clearTimeout(timer)
  timer = setTimeout(() => emit('search', value), 300)
}

function submit(): void {
  emit('submit', { picked: picked.value, quantity: quantity.value, note: note.value })
}
</script>

<template>
  <BaseDialog
    title="Entrada"
    variant="drawer"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="submit"
    >
      <SheetAlert
        :error="error"
        :conflict="conflict"
        @reload="emit('reload')"
      />

      <div
        v-if="target"
        class="chosen"
      >
        <span class="label">Item</span>
        <strong>{{ target.name }}</strong>
        <BaseButton
          v-if="!preset"
          @click="emit('change')"
        >
          Trocar item
        </BaseButton>
      </div>
      <div
        v-else
        class="finder"
      >
        <BaseInput
          :model-value="text"
          label="Item"
          :error="fieldErrors.item ?? searchError"
          @update:model-value="typed"
        />
        <p
          v-if="searching || targetLoading"
          class="muted"
        >
          Buscando…
        </p>
        <ul
          v-else-if="candidates.length > 0"
          class="results"
          aria-label="Itens de Estoque"
        >
          <li
            v-for="candidate in candidates"
            :key="candidate.id"
          >
            <button
              type="button"
              class="result"
              @click="emit('pick', candidate.id)"
            >
              {{ candidate.name }}
            </button>
          </li>
        </ul>
        <p
          v-else
          class="muted"
        >
          Nenhum item de Estoque encontrado.
        </p>
      </div>

      <template v-if="target">
        <BaseSelect
          v-for="option in target.options"
          :key="option.optionId"
          :model-value="picked[option.optionId] ?? ''"
          :label="option.name"
          :options="[{ value: '', label: 'Escolha…' }, ...option.choices.map((choice) => ({ value: choice.id, label: choice.label }))]"
          :error="fieldErrors[`option-${option.optionId}`] ?? null"
          @update:model-value="(choiceId) => (picked = { ...picked, [option.optionId]: choiceId })"
        />
      </template>

      <BaseInput
        v-model="quantity"
        label="Quantidade"
        inputmode="numeric"
        :error="fieldErrors.quantity ?? null"
      />
      <BaseInput
        v-model="note"
        label="Observação"
        hint="Opcional."
        :error="fieldErrors.note ?? null"
      />

      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Registrar entrada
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
  gap: 16px;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.chosen {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.label {
  font-weight: 600;
}
.finder {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.results {
  display: flex;
  flex-direction: column;
  max-height: 240px;
  margin: 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
.result {
  width: 100%;
  min-height: var(--enc-control-height, 32px);
  padding: 4px 10px;
  border: 0;
  border-bottom: 1px solid var(--enc-hairline);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
