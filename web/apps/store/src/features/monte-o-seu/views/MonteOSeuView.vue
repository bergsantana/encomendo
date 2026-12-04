<script setup lang="ts">
/**
 * MonteOSeuView is "Monte o seu" with the cart behind it: it lists the items,
 * opens the options sheet for an item that has client options, and puts
 * items in the cart (useItemPicker). It is the `/monte` screen; the home page
 * shows the same section through StoreHome when it is the only one on.
 *
 * `/monte?item={id}` is where a store's ad for one item leads (ADR 0043): once
 * the catalog is there, that item's detail opens, once. An id the page does not
 * list (unknown, archived or not on the page) is ignored quietly, and the query,
 * the ad's `utm_*` among it, is left as it came.
 */
import { CatalogBrowser, ItemDetail, OptionsSheet } from '@encomendo/storefront'
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'

import { usePageStore } from '../../../stores/page'
import { useItemPicker } from '../useItemPicker'

const page = usePageStore()
const { quantities, readyNow, sheetItem, picks, detailItem, add, change, choose, addWithOptions, closeSheet, openDetail, closeDetail, detailShipping } = useItemPicker()

const catalog = computed(() => page.catalog)

const route = useRoute()
const asked = typeof route.query.item === 'string' ? route.query.item : null
let opened = false

watch(
  catalog,
  (loaded) => {
    if (opened || asked === null || loaded === null) return
    opened = true
    const found = loaded.items.find((item) => item.id === asked)
    if (found !== undefined) openDetail(found)
  },
  { immediate: true },
)
</script>

<template>
  <div>
    <div class="monte">
      <p
        v-if="page.catalogLoading && catalog === null"
        role="status"
      >
        Carregando a loja…
      </p>
      <p
        v-else-if="page.error"
        role="alert"
      >
        {{ page.error }}
      </p>
      <CatalogBrowser
        v-else-if="catalog"
        :items="catalog.items"
        :categories="catalog.categories"
        :words="page.words"
        :quantities="quantities"
        :ready-now="readyNow"
        :filtered="page.fitsValue !== null"
        :display="page.page?.catalogDisplay"
        @add="add"
        @change="change"
        @open="openDetail"
      />
    </div>
    <!-- The item detail and the sheet are fixed to the viewport, so they stay outside the size container (docs/plans/store-styles-phases-3-4.md). The sheet comes last, so it covers the detail it was opened from. -->
    <ItemDetail
      v-if="detailItem"
      :item="detailItem"
      :quantity="quantities[detailItem.id] ?? 0"
      :ready-now="readyNow[detailItem.id] === true"
      :display="page.page?.catalogDisplay"
      :shipping="detailShipping.view.value"
      @shipping-cep="detailShipping.setCep"
      @calculate-shipping="detailShipping.calculate"
      @add="add(detailItem)"
      @change="change(detailItem, $event)"
      @close="closeDetail"
    />
    <OptionsSheet
      v-if="sheetItem"
      :item="sheetItem"
      :picks="picks"
      @choose="choose"
      @add="addWithOptions"
      @close="closeSheet"
    />
  </div>
</template>

<style scoped>
/* CatalogBrowser lays out by the `store` container, as it does inside StoreHome. */
.monte {
  container: store / inline-size;
}
</style>
