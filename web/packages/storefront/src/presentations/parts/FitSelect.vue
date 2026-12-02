<script setup lang="ts">
/**
 * FitSelect is Esportiva's "Serve em" decision (ADR 0036): the store's own
 * question as the label of a select whose first option is "Escolha" and then
 * the field's values, with "Alterar" (moves focus to the select) and "Ver
 * tudo" (`selectFits(null)`) beside it. Choosing a value emits `selectFits`;
 * choosing "Escolha" again reads as "Ver tudo", since both mean no value.
 * The fits state is the page's: the select only shows `fits.selected`.
 * `focus()` moves focus to the select, for the hero's fit button.
 */
import type { StoreFilter } from '@encomendo/api'
import { BaseSelect } from '@encomendo/ui'
import { IconChevronRight, IconPencil } from '@tabler/icons-vue'
import { computed, ref } from 'vue'

import { fitAnchor } from '../../appearance/targets'
import type { FitsState } from '../homeContract'

const props = defineProps<{
  filter: StoreFilter
  fits: FitsState
}>()

const emit = defineEmits<{
  /** selectFits is a value's id, or null for "Ver tudo". */
  selectFits: [valueId: string | null]
}>()

const root = ref<HTMLElement | null>(null)
const chosen = computed(() => props.filter.values.find((value) => value.id === props.fits.selected))
const options = computed(() => [{ value: '', label: 'Escolha' }, ...props.filter.values.map((value) => ({ value: value.id, label: value.label }))])
/** model is the select's value: the chosen id, or '' (the "Escolha" option) when there is none. */
const model = computed({
  get: () => props.fits.selected ?? '',
  set: (value: string) => emit('selectFits', value === '' ? null : value),
})

/** focus moves focus to the select. */
function focus(): void {
  root.value?.querySelector<HTMLElement>('select')?.focus()
}

defineExpose({ focus })
</script>

<template>
  <div
    :id="fitAnchor"
    ref="root"
    class="fit-select"
  >
    <BaseSelect
      v-model="model"
      class="fit-select__select"
      :label="filter.question"
      :options="options"
    />
    <div class="fit-select__actions">
      <button
        v-if="chosen"
        type="button"
        class="fit-select__action"
        @click="focus"
      >
        <IconPencil
          :size="18"
          aria-hidden="true"
        />
        Alterar
      </button>
      <button
        v-if="chosen || !fits.answered"
        type="button"
        class="fit-select__action"
        @click="emit('selectFits', null)"
      >
        Ver tudo
        <IconChevronRight
          :size="18"
          aria-hidden="true"
        />
      </button>
    </div>
    <p
      v-if="chosen"
      class="fit-select__hint"
    >
      Mostramos só o que serve para {{ chosen.label }}.
    </p>
    <p
      v-if="chosen && fits.nothingForSelected"
      class="fit-select__hint"
      role="status"
    >
      Nada para {{ chosen.label }} ainda. Veja tudo ou fale com a loja.
    </p>
  </div>
</template>

<style scoped>
.fit-select {
  display: grid;
  gap: 8px;
  color: #fff;
}
.fit-select :deep(.enc-field__label) {
  font-family: var(--store-display-font, inherit);
  font-size: 22px;
  line-height: 1.1;
  text-transform: var(--store-heading-case, none);
  letter-spacing: 0.01em;
}
/* The select sits on graphite: a light field with dark text, 48 px, as the other controls. */
.fit-select :deep(.enc-field__select) {
  height: var(--enc-control-height, 48px);
  border-color: rgb(255 255 255 / 70%);
  font-size: 17px;
}
.fit-select__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 0 8px;
}
.fit-select__action {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: var(--enc-control-height, 48px);
  padding: 0 12px 0 0;
  border: 0;
  background: none;
  color: #fff;
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.fit-select__action:hover {
  text-decoration: underline;
}
.fit-select__hint {
  margin: 0;
  color: rgb(255 255 255 / 86%);
  font-size: 15px;
}
</style>
