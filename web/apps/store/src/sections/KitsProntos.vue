<script setup lang="ts">
/**
 * KitsProntos is the "Kits prontos" section: one card per kit, or the empty
 * words ("Nenhum kit no momento.", and with the "Serve em" filter on "Nenhum
 * kit para {valor}."). It only lists; the page decides what "Ver kit" does.
 */
import type { StoreKit, StoreWords } from '@encomendo/api'
import { KitCard } from '@encomendo/storefront'
import { useId } from 'vue'

defineProps<{
  kits: StoreKit[]
  words: StoreWords
  /** fitsLabel is the chosen "Serve em" value, when the page is filtered. */
  fitsLabel?: string
}>()

defineEmits<{ open: [kitId: string] }>()

const titleId = useId()
</script>

<template>
  <section
    class="kits"
    :aria-labelledby="titleId"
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
@media (min-width: 641px) {
  .kits__list {
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  }
}
</style>
