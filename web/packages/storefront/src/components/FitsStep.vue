<script setup lang="ts">
/**
 * FitsStep is the first step of a store with a "Filtro da página" ("Serve
 * em"): the question, the field's values as large chips and "Ver tudo". Once
 * a value is chosen it can be shown `compact`, as the chip "{valor} ×" that
 * stays at the top while the client moves around the page.
 */
import type { StoreFilter } from '@encomendo/api'
import { IconX } from '@tabler/icons-vue'
import { computed } from 'vue'

const props = defineProps<{
  filter: StoreFilter
  /** selected is the chosen value's id, or null for "Ver tudo". */
  selected: string | null
  compact?: boolean
  /** nothingForSelected says the catalog has nothing for the chosen value. */
  nothingForSelected?: boolean
}>()

defineEmits<{ select: [valueId: string | null] }>()

const chosen = computed(() => props.filter.values.find((value) => value.id === props.selected))
</script>

<template>
  <section
    class="fits"
    :aria-label="filter.name"
  >
    <template v-if="compact && chosen">
      <button
        type="button"
        class="fits__chip fits__chip--chosen"
        :aria-label="`Remover filtro ${chosen.label}`"
        @click="$emit('select', null)"
      >
        {{ chosen.label }}
        <IconX
          :size="18"
          aria-hidden="true"
        />
      </button>
    </template>
    <template v-else>
      <h2 class="fits__title">
        {{ filter.question }}
      </h2>
      <ul class="fits__chips">
        <li
          v-for="value in filter.values"
          :key="value.id"
        >
          <button
            type="button"
            class="fits__chip"
            :class="{ 'fits__chip--chosen': value.id === selected }"
            :aria-pressed="value.id === selected"
            @click="$emit('select', value.id)"
          >
            {{ value.label }}
          </button>
        </li>
      </ul>
      <button
        type="button"
        class="fits__all"
        :aria-pressed="selected === null"
        @click="$emit('select', null)"
      >
        Ver tudo
      </button>
    </template>
    <p
      v-if="chosen"
      class="fits__hint"
    >
      Mostramos só o que serve para {{ chosen.label }}.
    </p>
    <p
      v-if="chosen && nothingForSelected"
      class="fits__hint"
      role="status"
    >
      Nada para {{ chosen.label }} ainda. Veja tudo ou fale com a loja.
    </p>
  </section>
</template>

<style scoped>
.fits {
  padding: 16px;
}
.fits__title {
  margin: 0 0 12px;
  font-size: 20px;
}
.fits__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.fits__chip {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
/* The chosen value is a selection, so it gets the yellow outline. */
.fits__chip--chosen {
  border-color: var(--enc-ink);
  outline: 3px solid var(--enc-accent);
  outline-offset: 0;
}
.fits__all {
  min-height: var(--enc-control-height, 48px);
  margin-top: 8px;
  padding: 0 4px;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  text-decoration: underline;
  cursor: pointer;
}
.fits__hint {
  margin: 8px 0 0;
  color: var(--enc-ink-secondary);
}
</style>
