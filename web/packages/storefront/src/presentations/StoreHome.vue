<script setup lang="ts">
/**
 * StoreHome is the home of a store page under its header: it picks the
 * composition of the page's style from the registry (Padrão when the key is
 * missing, unknown or not a style with code behind it, ADR 0036), hands it
 * the same props and passes its events up unchanged.
 *
 * Props (StoreHomeProps): page, catalog, catalogState {loading, error}, fits
 * {selected, answered, nothingForSelected}, view ('home' | 'kits'), cart
 * {quantities, readyNow, quote, quoting, count}, links {kits, build, order},
 * trackingHost. Events (StoreHomeEmits): selectFits, openKit, add,
 * change, openItem, navigate, section, track, retryCatalog.
 *
 * Its root is the `store` size container every composition's container
 * queries read, so the admin preview's 390 px frame lays out as a phone. The
 * cart bar and every sheet must stay outside it: a size container is the
 * containing block of fixed descendants and would clip them.
 */
import type { SectionTarget, StoreItem } from '@encomendo/api'
import { computed } from 'vue'

import type { HomeTarget, StoreHomeEmits, StoreHomeProps } from './homeContract'
import PadraoHome from './PadraoHome.vue'
import { presentationFor } from './registry'

const props = defineProps<StoreHomeProps>()
const emit = defineEmits<StoreHomeEmits>()

const home = computed(() => presentationFor(props.page.presentationKey)?.home ?? PadraoHome)
</script>

<template>
  <div class="store-home">
    <component
      :is="home"
      v-bind="props"
      @select-fits="(valueId: string | null) => emit('selectFits', valueId)"
      @open-kit="(kitId: string) => emit('openKit', kitId)"
      @add="(item: StoreItem) => emit('add', item)"
      @change="(item: StoreItem, quantity: number) => emit('change', item, quantity)"
      @open-item="(item: StoreItem) => emit('openItem', item)"
      @navigate="(target: HomeTarget) => emit('navigate', target)"
      @section="(target: SectionTarget) => emit('section', target)"
      @track="(token: string) => emit('track', token)"
      @retry-catalog="emit('retryCatalog')"
    />
  </div>
</template>

<style scoped>
.store-home {
  container: store / inline-size;
}
</style>
