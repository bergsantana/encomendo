<script setup lang="ts">
/**
 * KitsSection is the "Kits prontos" section: one card per kit, or the empty
 * words ("Nenhum kit no momento.", and with the "Serve em" filter on "Nenhum
 * kit para {valor}."). It only lists; the page decides what "Ver kit" does.
 * Its columns follow the `store` container, not the window, so the admin
 * preview lays it out as the store page does.
 */
import type { CatalogDisplay, StoreKit, StoreWords } from '@encomendo/api'
import { useId } from 'vue'

import KitCard from '../../components/KitCard.vue'

defineProps<{
  kits: StoreKit[]
  words: StoreWords
  /** fitsLabel is the chosen "Serve em" value, when the page is filtered. */
  fitsLabel?: string
  /** variant is how each KitCard is drawn; 'tile' by default. */
  variant?: 'tile' | 'row'
  /** display is "Exibição de preços", passed to each card. */
  display?: CatalogDisplay
}>()

defineEmits<{ open: [kitId: string] }>()

const titleId = useId()
</script>

<template>
  <section
    id="kits"
    class="kits"
    :aria-labelledby="titleId"
    data-edit-group="catalogo"
  >
    <h2
      :id="titleId"
      class="kits__title"
    >
      Kits prontos
    </h2>
    <p v-if="kits.length === 0">
      {{ fitsLabel ? `Nenhum kit para ${fitsLabel}.` : 'Nenhum kit no momento.' }}
    </p>
    <ul
      v-else
      class="kits__list"
    >
      <li
        v-for="kit in kits"
        :key="kit.id"
      >
        <KitCard
          :kit="kit"
          :words="words"
          :variant="variant"
          :display="display"
          @open="$emit('open', $event)"
        />
      </li>
    </ul>
  </section>
</template>

<style scoped>
.kits__title {
  margin: 0 0 12px;
  font-size: 1.25rem;
}
.kits__list {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
@container store (min-width: 641px) {
  .kits__list {
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  }
}
</style>
