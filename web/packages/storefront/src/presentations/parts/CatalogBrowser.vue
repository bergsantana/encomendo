<script setup lang="ts">
/**
 * CatalogBrowser is the "Monte o seu" section: category chips ("Todas", then
 * the store's categories), the search "Buscar {peça}" and one card per item.
 * The chips and the search only narrow what is already on the page; what is
 * in the cart, and whether an item is "Pronta entrega", come from the parent.
 * The chosen category is the `category` model, so a style's tiles or rail can
 * set it too; left unbound, the chips keep it themselves. Its columns follow
 * the `store` container, not the window: one list column, or with `variant`
 * 'tile' a grid of photo tiles, two columns from 641 px and three from 1100 px
 * (where a style puts the order column beside it). A style may put its own
 * category entry (photo tiles) in the `lead` slot, under the title, and call
 * the exposed `reveal()` to bring the results into view after a choice there.
 * A style that draws its own filters (Esportiva's column and sheet) sets
 * `bare` and binds the `category` and `search` models itself, so
 * the matching below stays the only copy; `variant` 'row' lays the cards out
 * as Esportiva's compact rows. Choosing an item's name or photo emits `open`
 * with the item: its detail (ItemDetail) is a sheet fixed to the viewport, so
 * the page draws it, not this size container.
 */
import type { CatalogDisplay, StoreCategory, StoreItem, StoreWords } from '@encomendo/api'
import { BaseInput } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import ItemCard from '../../components/ItemCard.vue'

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
  /** variant is how each ItemCard is drawn; 'list' by default. */
  variant?: 'list' | 'tile' | 'row'
  /** bare leaves out the chips and the search; a style with its own filters sets it and binds the models. */
  bare?: boolean
  /** display is "Exibição de preços", passed to each card. */
  display?: CatalogDisplay
}>()

const emit = defineEmits<{
  add: [item: StoreItem]
  /** change carries the new quantity, 0 to 99. */
  change: [item: StoreItem, quantity: number]
  /** open asks for an item's detail (its name or photo was chosen); the page shows it outside the size container. */
  open: [item: StoreItem]
}>()

/** category is the chosen category's id, or null for "Todas". */
const category = defineModel<string | null>('category', { default: null })
/** search is the typed text; left unbound, the search field keeps it itself. */
const search = defineModel<string>('search', { default: '' })
const titleId = useId()
const results = ref<HTMLElement | null>(null)

/** reveal scrolls the chips, the search and the list into view, for a choice made above them. */
function reveal(): void {
  results.value?.scrollIntoView({ block: 'start' })
}

defineExpose({ reveal })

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
    id="monte-o-seu"
    class="build"
    :aria-labelledby="titleId"
    data-edit-group="catalogo"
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
      <slot name="lead" />
      <div
        ref="results"
        class="build__results"
      >
        <ul
          v-if="!bare && categories.length > 0"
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
          v-if="!bare"
          v-model="search"
          :label="`Buscar ${words.item}`"
        />

        <p v-if="shown.length === 0 && narrowed">
          Nada encontrado.
        </p>
        <ul
          v-else
          class="build__list"
          :class="{ 'build__list--tile': variant === 'tile', 'build__list--row': variant === 'row' }"
        >
          <li
            v-for="item in shown"
            :key="item.id"
          >
            <ItemCard
              :item="item"
              :quantity="quantities[item.id] ?? 0"
              :ready-now="readyNow[item.id] === true"
              :variant="variant"
              :display="display"
              @add="emit('add', item)"
              @change="emit('change', item, $event)"
              @open="emit('open', item)"
            />
          </li>
        </ul>
      </div>
    </template>
  </section>
</template>

<style scoped>
.build__title {
  margin: 0 0 12px;
  font-size: 1.25rem;
}
.build__results {
  scroll-margin-top: 16px;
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
@container store (min-width: 641px) {
  .build__list {
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  }
  .build__list--tile {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
  }
}
@container store (min-width: 1100px) {
  .build__list--tile {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
/* Rows stay one column on a phone and become cards that fill the room from 641 px. */
.build__list--row {
  gap: 8px;
}
@container store (min-width: 641px) {
  .build__list--row {
    grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
    gap: 16px;
  }
}
</style>
