<script setup lang="ts">
/**
 * FilterSheet is the phone's "Filtros" sheet (ADR 0036): the same filters as
 * the wide column, a full-screen BaseDialog on a phone, with "Ver resultados"
 * and "Fechar". The filters apply as they are touched, so both buttons only
 * close it, and BaseDialog hands focus back to "Filtrar".
 *
 * The page's root is a size container, and a container is the containing
 * block of fixed descendants, so a sheet drawn inside it would be clipped to
 * the page and not cover the screen. The sheet is teleported to the store
 * frame (`.enc-store`), which is not a container and still carries the
 * style's colours and fonts, or to the body when there is no frame.
 */
import type { StoreCategory, StoreWords } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref } from 'vue'

import CatalogFilters from './CatalogFilters.vue'

defineProps<{
  categories: StoreCategory[]
  words: StoreWords
}>()

const emit = defineEmits<{ close: [] }>()

const category = defineModel<string | null>('category', { default: null })
const search = defineModel<string>('search', { default: '' })
const anchor = ref<HTMLElement | null>(null)
/** target is the element the sheet is drawn in, outside the page's size container. */
const target = computed<HTMLElement>(() => anchor.value?.closest<HTMLElement>('.enc-store') ?? document.body)
</script>

<template>
  <span
    ref="anchor"
    hidden
  />
  <Teleport
    v-if="anchor"
    :to="target"
  >
    <BaseDialog
      title="Filtros"
      @close="emit('close')"
    >
      <CatalogFilters
        v-model:category="category"
        v-model:search="search"
        :categories="categories"
        :words="words"
      />
      <div class="filter-sheet__actions enc-sheet-actions">
        <BaseButton
          variant="primary"
          @click="emit('close')"
        >
          Ver resultados
        </BaseButton>
        <BaseButton @click="emit('close')">
          Fechar
        </BaseButton>
      </div>
    </BaseDialog>
  </Teleport>
</template>

<style scoped>
.filter-sheet__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 16px;
}
</style>
