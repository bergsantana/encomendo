<script setup lang="ts">
/**
 * StoreFrame is the root of a store page: the density, the owner's colour and
 * the colour roles of the page's style. `data-presentation` and the roles come
 * from the registry entry, never from the raw key the server sent, and the
 * style's display font loads once per key. Padrão (no entry) sets the colour
 * only, as the page always did. It is not a size container: the cart bar and
 * every sheet are fixed to the viewport and `container-type` would clip them
 * (docs/plans/store-styles-phases-3-4.md).
 */
import type { PaletteColour } from '@encomendo/api'
import { computed, watch } from 'vue'

import { brandStyle } from '../palette'
import { presentationFor } from './registry'
import { roleVariables } from './roles'

const props = defineProps<{
  /** presentationKey is the key `StorePage` carries; an unknown or missing one reads as Padrão. */
  presentationKey?: string
  colour: PaletteColour
}>()

const entry = computed(() => presentationFor(props.presentationKey))
const style = computed(() => ({
  ...brandStyle(props.colour),
  ...(entry.value === undefined ? {} : roleVariables(entry.value, props.colour)),
}))

watch(
  () => entry.value?.key,
  () => {
    // A face that fails to load leaves the fallback fonts: the page stays usable.
    entry.value?.loadFont().catch(() => undefined)
  },
  { immediate: true },
)
</script>

<template>
  <div
    class="enc-store enc-density-store"
    :data-presentation="entry?.key"
    :style="style"
  >
    <slot />
  </div>
</template>

<style scoped>
.enc-store {
  background: var(--store-ground, transparent);
}
</style>
