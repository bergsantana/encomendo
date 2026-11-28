<script setup lang="ts">
/**
 * MonteOSeu is the "Monte o seu" section: category chips ("Todas", then the
 * store's categories), the search "Buscar {peça}" and one card per item. The
 * chips and the search only narrow what is already on the page; what is in the
 * cart, and whether an item is "Pronta entrega", come from the parent.
 */
import type { StoreCategory, StoreItem, StoreWords } from '@encomendo/api'
import { ItemCard } from '@encomendo/storefront'
import { BaseInput } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

const props = defineProps<{
  items: StoreItem[]
  categories: StoreCategory[]
  words: StoreWords
  /** quantities are how many of each item are in the cart, by item id. */
  quantities: Record<string, number>
  /** readyNow lists the items the quote says are "Pronta entrega". */
  readyNow: Record<string, boolean>
  /** filtered says the "Serve em" filter is on, so an empty list reads "Nada encontrado.". */
  filtered?: boolean
}>()

const emit = defineEmits<{
  add: [item: StoreItem]
  /** change carries the new quantity, 0 to 99. */
  change: [item: StoreItem, quantity: number]
}>()

const category = ref<string | null>(null)
const search = ref('')
const titleId = useId()

/** plain lowers case and drops accents, so "pecas" finds "Peças". */
function plain(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase('pt-BR')
}

const shown = computed(() => {
  const term = plain(search.value.trim())
  return props.items.filter((item) => (category.value === null || item.categoryId === category.value) && (term === '' || plain(item.name).includes(term)))
})
const narrowed = computed(() => category.value !== null || search.value.trim() !== '' || props.filtered === true)
</script>

<template>
  <section
    class="build"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="build__title"
    >
      Monte o seu
    </h2>

    <p v-if="items.length === 0 && !filtered">
      Nada disponível no momento.
    </p>
    <template v-else>
      <ul
        v-if="categories.length > 0"
        class="build__chips"
        aria-label="Categorias"
      >
        <li>
          <button
            type="button"
            class="build__chip"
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
            class="build__chip"
            :aria-pressed="category === option.id"
            @click="category = option.id"
          >
            {{ option.name }}
          </button>
        </li>
      </ul>

      <BaseInput
        v-model="search"
        :label="`Buscar ${words.item}`"
      />

      <p v-if="shown.length === 0 && narrowed">
        Nada encontrado.
      </p>
      <ul
        v-else
        class="build__list"
      >
        <li
          v-for="item in shown"
          :key="item.id"
        >
          <ItemCard
            :item="item"
            :quantity="quantities[item.id] ?? 0"
            :ready-now="readyNow[item.id] === true"
            @add="emit('add', item)"
            @change="emit('change', item, $event)"
          />
        </li>
      </ul>
    </template>
  </section>
</template>

<style scoped>
.build__title {
  margin: 0 0 12px;
  font-size: 1.25rem;
}
.build__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 0 0 12px;
  padding: 0;
  list-style: none;
}
.build__chip {
  min-height: var(--enc-control-height);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  cursor: pointer;
}
.build__chip[aria-pressed='true'] {
  border-color: var(--enc-ink);
  box-shadow: inset 0 0 0 2px var(--enc-accent);
  font-weight: 600;
}
.build__list {
  display: grid;
  gap: 12px;
  margin: 12px 0 0;
  padding: 0;
  list-style: none;
}
@media (min-width: 641px) {
  .build__list {
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  }
}
</style>
