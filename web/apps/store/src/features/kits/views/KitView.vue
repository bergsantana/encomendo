<script setup lang="ts">
/**
 * KitView is one kit at `/kits/:id`: its items with "Trocar", the options of
 * each item and "Adicionar ao pedido". The price it shows is the server's.
 */
import { KitDetail, SwapSheet } from '@encomendo/storefront'
import { watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { usePageStore } from '../../../stores/page'
import { chooseWords, useDetailShipping } from '../../shipping/useDetailShipping'
import { useKitStore } from '../store'

const route = useRoute()
const router = useRouter()
const page = usePageStore()
const kits = useKitStore()
const shipping = useDetailShipping(() => ({ line: kits.line, blocked: chooseWords(kits.missingNames) }))

watch(
  () => route.params.id,
  (id) => {
    if (typeof id === 'string') void kits.load(id)
  },
  { immediate: true },
)

function swapped(itemId: string): string | null {
  return kits.swaps.find((swap) => swap.itemId === itemId)?.withItemId ?? null
}
</script>

<template>
  <div>
    <BackLink :to="{ name: 'home', query: page.sections.kits && page.sections.build ? { secao: 'kits' } : {} }" />
    <p
      v-if="kits.status === 'loading' || kits.status === 'idle'"
      role="status"
    >
      Carregando a loja…
    </p>
    <template v-else-if="kits.status === 'not_found'">
      <p>Este kit não está mais disponível.</p>
    </template>
    <p
      v-else-if="kits.status === 'failed'"
      role="alert"
    >
      {{ kits.error }}
    </p>
    <template v-else-if="kits.kit">
      <KitDetail
        :kit="kits.kit"
        :words="page.words"
        :swaps="kits.swaps"
        :picks="kits.picks"
        :price="kits.price"
        :display="page.page?.catalogDisplay"
        :added="kits.added"
        :shipping="shipping.view.value"
        @shipping-cep="shipping.setCep"
        @calculate-shipping="shipping.calculate"
        @swap="kits.swapping = $event"
        @choose="kits.choose"
        @add="kits.addToOrder"
        @view-order="router.push('/pedido')"
      />
      <SwapSheet
        v-if="kits.swappingItem"
        :kit="kits.kit"
        :item="kits.swappingItem"
        :words="page.words"
        :current="swapped(kits.swappingItem.itemId)"
        @use="kits.swapTo(kits.swappingItem.itemId, $event)"
        @original="kits.backToOriginal(kits.swappingItem.itemId)"
        @close="kits.swapping = null"
      />
    </template>
  </div>
</template>
