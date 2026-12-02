<script setup lang="ts">
/**
 * StoreFrame is the root of a store page: the density, the owner's colour and
 * the colour roles of the page's style. `data-presentation` and the roles come
 * from the registry entry, never from the raw key the server sent, and the
 * style's display font loads once per key. Padrão (no entry) sets the colour
 * only, as the page always did. A `theme` ("Cores da loja", ADR 0037) is
 * spread last, so its colours win over the style's roles and the swatch; no
 * theme changes nothing. It is not a size container: the cart bar and
 * every sheet are fixed to the viewport and `container-type` would clip them
 * (docs/plans/store-styles-phases-3-4.md).
 */
import type { PaletteColour, StoreTheme } from '@encomendo/api'
import { computed, watch } from 'vue'

import { themeVariables } from '../appearance/theme'
import { brandStyle } from '../palette'
import { presentationFor } from './registry'
import { roleVariables } from './roles'

const props = defineProps<{
  /** presentationKey is the key `StorePage` carries; an unknown or missing one reads as Padrão. */
  presentationKey?: string
  colour: PaletteColour
  /** theme is "Cores da loja"; left out, the page keeps the style's colours and the swatch. */
  theme?: StoreTheme
}>()

const entry = computed(() => presentationFor(props.presentationKey))
/** themed says the owner picked "Cores da loja", so parts that draw on the owner's colour read the theme's roles instead. */
const themed = computed(() => Object.keys(themeVariables(props.theme)).length > 0)
const style = computed(() => ({
  ...brandStyle(props.colour),
  ...(entry.value === undefined ? {} : roleVariables(entry.value, props.colour)),
  ...themeVariables(props.theme),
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
    :data-themed="themed ? '' : undefined"
    :style="style"
  >
    <slot />
  </div>
</template>

<style scoped>
/*
 * The frame declares its own text colour: the body resolves `color` from the
 * root's --enc-ink, and a descendant inherits that resolved colour, not the
 * variable. Without this, a theme that sets --enc-ink here would leave every
 * text that does not set its own colour in the root ink (ADR 0037). With no
 * theme --enc-ink is the root's, so today's pages are unchanged.
 */
.enc-store {
  /*
   * The three fixed colours of the page's chrome (a graphite scrim, white on
   * it, the black of a photo shade), named once: the header, the hero and the
   * footer read them with these same values as fallbacks.
   */
  --store-graphite: #1b1d20;
  --store-white: #fff;
  --store-black: #000;
  background: var(--store-ground, transparent);
  color: var(--enc-ink);
}
</style>
