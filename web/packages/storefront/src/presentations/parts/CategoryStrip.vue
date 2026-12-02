<script setup lang="ts">
/**
 * CategoryStrip is Esportiva's technical category strip (ADR 0036): one
 * segment per category with at least one item on the page, "Todas" first,
 * each with the first usable item photo as a thumbnail or, without one, its
 * name alone. It scrolls inside itself (`overflow-x: auto`), never the page.
 * The chosen segment is the `category` model and shows pressed, with the
 * owner's colour as a bar under it.
 */
import type { StoreCategory, StoreItem } from '@encomendo/api'
import { computed } from 'vue'

import { categoryEntries } from './categoryTiles'

const props = defineProps<{
  categories: StoreCategory[]
  items: StoreItem[]
}>()

/** category is the chosen category's id, or null for "Todas". */
const category = defineModel<string | null>('category', { default: null })

const entries = computed(() => categoryEntries(props.categories, props.items))
</script>

<template>
  <ul
    v-if="entries.length > 0"
    class="strip"
    aria-label="Categorias"
  >
    <li>
      <button
        type="button"
        class="strip__segment"
        :aria-pressed="category === null"
        @click="category = null"
      >
        <span class="strip__name">Todas</span>
      </button>
    </li>
    <li
      v-for="entry in entries"
      :key="entry.id"
    >
      <button
        type="button"
        class="strip__segment"
        :aria-pressed="category === entry.id"
        @click="category = entry.id"
      >
        <img
          v-if="entry.photo"
          class="strip__photo"
          :src="entry.photo"
          alt=""
        >
        <span class="strip__name">{{ entry.name }}</span>
      </button>
    </li>
  </ul>
</template>

<style scoped>
.strip {
  display: flex;
  margin: 0;
  padding: 0;
  overflow-x: auto;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
  list-style: none;
}
.strip > li {
  flex: 1 0 auto;
}
.strip > li + li {
  border-left: 1px solid var(--enc-hairline);
}
.strip__segment {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  box-sizing: border-box;
  width: 100%;
  min-height: 64px;
  padding: 0 20px;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  white-space: nowrap;
  cursor: pointer;
}
.strip__segment:hover {
  background: var(--enc-hover);
}
.strip__photo {
  flex: none;
  width: 48px;
  height: 48px;
  object-fit: cover;
  border-radius: 2px;
}
.strip__name {
  font-family: var(--store-display-font, inherit);
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 0.01em;
  text-transform: var(--store-heading-case, none);
}
/* The chosen segment is told by weight and the owner's bar, not by colour alone. */
.strip__segment[aria-pressed='true']::after {
  content: '';
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  height: 4px;
  background: var(--enc-brand, var(--enc-ink));
}
.strip__segment[aria-pressed='true'] .strip__name {
  text-decoration: underline;
  text-decoration-thickness: 2px;
  text-underline-offset: 4px;
}
@container store (max-width: 640px) {
  .strip__segment {
    min-height: 56px;
    padding: 0 14px;
  }
  .strip__photo {
    width: 40px;
    height: 40px;
  }
  .strip__name {
    font-size: 18px;
  }
}
</style>
