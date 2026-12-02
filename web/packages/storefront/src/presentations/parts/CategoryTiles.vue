<script setup lang="ts">
/**
 * CategoryTiles are the photo tiles of a styled page's categories: one tile
 * per category with at least one item on the page, at most eight. A tile's
 * photo is the first photo of the first item of its category whose URL
 * passes `safeUrl`; a category with none is a text tile, never a stock or
 * drawn image (ADR 0036). Choosing a tile emits `choose` with the category's
 * id; the page sets the catalog's category and scrolls to the grid. Four
 * columns, two on a phone-wide `store` container.
 */
import type { StoreCategory, StoreItem } from '@encomendo/api'
import { computed } from 'vue'

import { categoryEntries } from './categoryTiles'

const props = defineProps<{
  categories: StoreCategory[]
  items: StoreItem[]
  /** selected is the catalog's chosen category, shown pressed. */
  selected: string | null
}>()

defineEmits<{ choose: [categoryId: string] }>()

/** maxTiles keeps the tiles to two rows wide: more categories stay in the catalog's chips. */
const maxTiles = 8

const tiles = computed(() => categoryEntries(props.categories, props.items).slice(0, maxTiles))
</script>

<template>
  <ul
    v-if="tiles.length > 0"
    class="tiles"
  >
    <li
      v-for="tile in tiles"
      :key="tile.id"
    >
      <button
        type="button"
        class="tile"
        :class="{ 'tile--text': !tile.photo }"
        :aria-pressed="selected === tile.id"
        @click="$emit('choose', tile.id)"
      >
        <img
          v-if="tile.photo"
          class="tile__photo"
          :src="tile.photo"
          alt=""
        >
        <span class="tile__name">{{ tile.name }}</span>
      </button>
    </li>
  </ul>
</template>

<style scoped>
.tiles {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.tile {
  position: relative;
  display: flex;
  align-items: flex-end;
  box-sizing: border-box;
  width: 100%;
  aspect-ratio: 4 / 3;
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: #1b1d20;
  color: #fff;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.tile__photo {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
/* The name sits on a flat graphite strip, so it reads on any photo. */
.tile__name {
  position: relative;
  box-sizing: border-box;
  width: 100%;
  padding: 8px 12px;
  background: rgb(27 29 32 / 84%);
  font-family: var(--store-display-font, inherit);
  font-style: var(--store-display-style, normal);
  font-weight: 700;
  font-size: 20px;
  line-height: 1.1;
  text-transform: var(--store-heading-case, none);
  overflow-wrap: anywhere;
}
/* Without a photo the tile is text on the page's surface, with the owner's colour as a rule. */
.tile--text {
  align-items: stretch;
  aspect-ratio: auto;
  min-height: 96px;
  border-top: 4px solid var(--enc-brand, var(--enc-ink));
  background: var(--store-surface, var(--enc-surface));
  color: var(--enc-ink);
}
.tile--text .tile__name {
  display: flex;
  align-items: flex-end;
  background: none;
}
/* The chosen tile is a selection, so it gets the yellow outline (design system). */
.tile[aria-pressed='true'] {
  outline: 3px solid var(--enc-accent);
  outline-offset: 2px;
}
@container store (min-width: 641px) {
  .tiles {
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 16px;
  }
  .tile:not(.tile--text) {
    aspect-ratio: 3 / 2;
  }
  .tile__name {
    font-size: 24px;
  }
}
</style>
