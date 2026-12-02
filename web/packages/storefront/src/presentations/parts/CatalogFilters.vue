<script setup lang="ts">
/**
 * CatalogFilters are Esportiva's filters, in one place for the wide column
 * and the phone's "Filtrar" sheet: "Todas" and the store's categories as
 * pressed buttons, then the search "Buscar {peça}". They only set the two
 * models; the catalog's own matching (CatalogBrowser) does the narrowing.
 */
import type { StoreCategory, StoreWords } from '@encomendo/api'
import { BaseInput } from '@encomendo/ui'

defineProps<{
  categories: StoreCategory[]
  words: StoreWords
}>()

/** category is the chosen category's id, or null for "Todas". */
const category = defineModel<string | null>('category', { default: null })
const search = defineModel<string>('search', { default: '' })
</script>

<template>
  <div class="filters">
    <section
      v-if="categories.length > 0"
      class="filters__group"
    >
      <h3 class="filters__title">
        Categorias
      </h3>
      <ul class="filters__list">
        <li>
          <button
            type="button"
            class="filters__option"
            :aria-pressed="category === null"
            @click="category = null"
          >
            Todas
          </button>
        </li>
        <li
          v-for="option in categories"
          :key="option.id"
        >
          <button
            type="button"
            class="filters__option"
            :aria-pressed="category === option.id"
            @click="category = option.id"
          >
            {{ option.name }}
          </button>
        </li>
      </ul>
    </section>
    <section class="filters__group">
      <h3 class="filters__title">
        Filtrar
      </h3>
      <BaseInput
        v-model="search"
        :label="`Buscar ${words.item}`"
      />
    </section>
  </div>
</template>

<style scoped>
.filters {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
}
.filters__group {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
}
.filters__title {
  margin: 0;
  font-family: var(--store-display-font, inherit);
  font-size: 20px;
  text-transform: var(--store-heading-case, none);
  letter-spacing: 0.01em;
}
.filters__list {
  display: grid;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.filters__option {
  box-sizing: border-box;
  width: 100%;
  min-height: var(--enc-control-height, 48px);
  padding: 0 12px;
  border: 0;
  border-left: 4px solid transparent;
  border-radius: 2px;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.filters__option:hover {
  background: var(--enc-hover);
}
/* The chosen category carries the owner's bar and a heavier weight: colour is never the only sign. */
.filters__option[aria-pressed='true'] {
  border-left-color: var(--enc-brand, var(--enc-ink));
  background: var(--enc-hover);
  font-weight: 700;
}
</style>
