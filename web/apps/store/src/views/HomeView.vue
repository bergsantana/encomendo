<script setup lang="ts">
/**
 * HomeView is the store page at `/`: StoreHome draws the page's style from
 * the page, the catalog and the cart, and this view acts on what the client
 * does there (the "Serve em" answer, a kit, an item, a link, a pasted order
 * link). `?secao=kits` is the kits view beside the two big choices. Nothing
 * here is an internal setting: the page only holds what the API sends a client.
 */
import { ItemDetail, OptionsSheet, StoreHome, type HomeCart, type HomeLinks, type HomeTarget } from '@encomendo/storefront'
import { computed, onMounted } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'

import { useItemPicker } from '../features/monte-o-seu/useItemPicker'
import { useSectionNavigation } from '../sectionNavigation'
import { useCartStore } from '../stores/cart'
import { usePageStore } from '../stores/page'

const page = usePageStore()
const cart = useCartStore()
const route = useRoute()
const router = useRouter()
const { go } = useSectionNavigation()
const { quantities, readyNow, sheetItem, picks, detailItem, add, change, choose, addWithOptions, closeSheet, openDetail, closeDetail, detailShipping } = useItemPicker()

const targets: Record<HomeTarget, RouteLocationRaw> = {
  kits: { name: 'home', query: { secao: 'kits' } },
  build: { name: 'monte' },
  order: { name: 'pedido' },
}
/** trackingHost is this store's host: "Acompanhar pedido" opens only its own links. */
const trackingHost = window.location.host

const links = computed<HomeLinks>(() => ({
  kits: router.resolve(targets.kits).href,
  build: router.resolve(targets.build).href,
  order: router.resolve(targets.order).href,
}))
const view = computed(() => (route.query.secao === 'kits' ? 'kits' : 'home'))
const fits = computed(() => ({ selected: page.fitsValue, answered: page.fitsAnswered, nothingForSelected: page.nothingForFits }))
const catalogState = computed(() => ({ loading: page.catalogLoading, error: page.error }))
const homeCart = computed<HomeCart>(() => ({ quantities: quantities.value, readyNow: readyNow.value, quote: cart.quote, quoting: cart.quoting, count: cart.count }))

/**
 * continueToItem finishes the way of an item's ad (`/monte?item={id}`, ADR 0043): a store that asked "{Serve em}" first sent the
 * visitor here with `?item=` kept, and once the question is answered (or "Ver tudo") Monte o seu opens with the item when the
 * catalog, narrowed by the answer, holds it, and without it when it does not.
 */
function continueToItem(): void {
  const item = route.query.item
  if (typeof item !== 'string' || page.needsFits || !page.sections.build) return
  const serves = page.catalog?.items.some((found) => found.id === item) === true
  void router.replace(serves ? { name: 'monte', query: { item } } : { name: 'monte' })
}

async function selectFits(valueId: string | null): Promise<void> {
  await page.chooseFits(valueId)
  continueToItem()
}

// The answer may be remembered from earlier in the visit: then the ad's link goes straight on.
onMounted(continueToItem)

function openKit(kitId: string): void {
  void router.push({ name: 'kit', params: { id: kitId } })
}

function navigate(target: HomeTarget): void {
  void router.push(targets[target])
}

function openTracking(token: string): void {
  // The state says the link came from the box, so a miss is worded "Não achamos este pedido". It never holds the token.
  void router.push({ name: 'acompanhar', params: { token }, state: { source: 'box' } })
}
</script>

<template>
  <div>
    <StoreHome
      v-if="page.page"
      :page="page.page"
      :catalog="page.catalog"
      :catalog-state="catalogState"
      :fits="fits"
      :view="view"
      :cart="homeCart"
      :links="links"
      :tracking-host="trackingHost"
      @select-fits="selectFits"
      @open-kit="openKit"
      @add="add"
      @change="change"
      @open-item="openDetail"
      @navigate="navigate"
      @section="go"
      @track="openTracking"
      @retry-catalog="page.loadCatalog()"
    />
    <!-- The item detail and the sheet are fixed to the viewport, so they stay outside StoreHome's size container (docs/plans/store-styles-phases-3-4.md). The sheet comes last, so it covers the detail it was opened from. -->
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
