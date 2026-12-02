<script setup lang="ts">
/**
 * FitBar is the "Serve em" decision of a styled page (ADR 0036). Before a
 * value is chosen, and after "Ver tudo", it is the existing FitsStep. Once a
 * value is chosen it shrinks to one bar, "{Serve em}: {valor}" with "Alterar"
 * (the FitsStep again, focus on its first value) and "Ver tudo"
 * (`selectFits(null)`). `focus()` moves focus to its first control, for the
 * hero's fit button.
 */
import type { StoreFilter, StoreWords } from '@encomendo/api'
import { IconChevronRight, IconPencil } from '@tabler/icons-vue'
import { computed, nextTick, ref } from 'vue'

import { fitAnchor } from '../../appearance/targets'
import FitsStep from '../../components/FitsStep.vue'
import type { FitsState } from '../homeContract'

const props = defineProps<{
  filter: StoreFilter
  words: StoreWords
  fits: FitsState
}>()

const emit = defineEmits<{
  /** selectFits is a value's id, or null for "Ver tudo". */
  selectFits: [valueId: string | null]
}>()

const root = ref<HTMLElement | null>(null)
const editing = ref(false)
const chosen = computed(() => props.filter.values.find((value) => value.id === props.fits.selected))
const fitsWord = computed(() => props.words.fits ?? props.filter.name)

/** focus moves focus to the first control: a value of the step, or "Alterar". */
function focus(): void {
  root.value?.querySelector<HTMLElement>('button')?.focus()
}

async function edit(): Promise<void> {
  editing.value = true
  await nextTick()
  focus()
}

function choose(valueId: string | null): void {
  editing.value = false
  emit('selectFits', valueId)
}

defineExpose({ focus })
</script>

<template>
  <div
    :id="fitAnchor"
    ref="root"
    class="fit-bar"
  >
    <section
      v-if="chosen && !editing"
      class="fit-bar__bar"
      :aria-label="filter.name"
    >
      <p class="fit-bar__label">
        {{ fitsWord }}: <strong>{{ chosen.label }}</strong>
      </p>
      <div class="fit-bar__actions">
        <button
          type="button"
          class="fit-bar__action"
          @click="edit"
        >
          <IconPencil
            :size="18"
            aria-hidden="true"
          />
          Alterar
        </button>
        <button
          type="button"
          class="fit-bar__action"
          @click="choose(null)"
        >
          Ver tudo
          <IconChevronRight
            :size="18"
            aria-hidden="true"
          />
        </button>
      </div>
      <p
        v-if="fits.nothingForSelected"
        class="fit-bar__hint"
        role="status"
      >
        Nada para {{ chosen.label }} ainda. Veja tudo ou fale com a loja.
      </p>
    </section>
    <FitsStep
      v-else
      class="fit-bar__step"
      :filter="filter"
      :selected="fits.selected"
      :nothing-for-selected="fits.nothingForSelected"
      @select="choose"
    />
  </div>
</template>

<style scoped>
.fit-bar__bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 16px;
  padding: 4px 8px 4px 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
.fit-bar__label {
  flex: 1 1 auto;
  min-width: 0;
  margin: 0;
  font-size: 17px;
  overflow-wrap: anywhere;
}
.fit-bar__actions {
  display: flex;
  flex-wrap: wrap;
}
.fit-bar__action {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: var(--enc-control-height, 48px);
  padding: 0 12px;
  border: 0;
  border-radius: var(--enc-radius-card);
  background: none;
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.fit-bar__action:hover {
  background: var(--enc-hover);
}
.fit-bar__hint {
  flex-basis: 100%;
  margin: 0 0 8px;
  color: var(--enc-ink-secondary);
}
.fit-bar__step {
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
</style>
