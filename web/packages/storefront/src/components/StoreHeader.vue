<script setup lang="ts">
/**
 * StoreHeader is the top of the store page: the brand band with the logo (or
 * the store's initials), the name, the short description, "Falar com a loja"
 * and the menu button, and under it the cover photo when the store has one.
 * The store name and description are shown as text, never as HTML.
 */
import type { PaletteColour } from '@encomendo/api'
import { IconBrandWhatsapp, IconMenu2 } from '@tabler/icons-vue'
import { computed } from 'vue'

import { initials, safeUrl, safeWhatsappUrl } from '../format'
import { brandStyle } from '../palette'

const props = defineProps<{
  name: string
  /** colour is the store's swatch. Left out, the band takes `--enc-brand` from an ancestor (see `brandStyle`). */
  colour?: PaletteColour
  description?: string
  /** logoUrl is the logo's `/api/v1/store/photos/{id}` URL. */
  logoUrl?: string
  coverUrl?: string
  /** whatsappUrl is the `wa.me` link the API sends; without it, "Falar com a loja" is not shown. */
  whatsappUrl?: string
}>()

defineEmits<{ menu: [] }>()

const band = computed(() => (props.colour === undefined ? undefined : brandStyle(props.colour)))
const logo = computed(() => safeUrl(props.logoUrl))
const cover = computed(() => safeUrl(props.coverUrl))
const whatsapp = computed(() => safeWhatsappUrl(props.whatsappUrl))
</script>

<template>
  <header class="store-header">
    <div
      class="store-header__band"
      :style="band"
    >
      <img
        v-if="logo"
        class="store-header__logo"
        :src="logo"
        :alt="`Logo de ${name}`"
      >
      <span
        v-else
        class="store-header__initials"
        aria-hidden="true"
      >{{ initials(name) }}</span>
      <div class="store-header__text">
        <h1 class="store-header__name">
          {{ name }}
        </h1>
        <p
          v-if="description"
          class="store-header__description"
        >
          {{ description }}
        </p>
      </div>
      <button
        type="button"
        class="store-header__menu"
        aria-label="Menu"
        @click="$emit('menu')"
      >
        <IconMenu2
          :size="24"
          aria-hidden="true"
        />
      </button>
    </div>
    <img
      v-if="cover"
      class="store-header__cover"
      :src="cover"
      alt=""
    >
    <a
      v-if="whatsapp"
      class="store-header__talk"
      :href="whatsapp"
      target="_blank"
      rel="noopener noreferrer"
    >
      <IconBrandWhatsapp
        :size="20"
        aria-hidden="true"
      />
      Falar com a loja
    </a>
  </header>
</template>

<style scoped>
.store-header__band {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  background: var(--enc-brand, var(--enc-primary));
  color: #fff;
}
.store-header__logo,
.store-header__initials {
  flex: none;
  width: 56px;
  height: 56px;
  border-radius: var(--enc-radius-card);
  background: #fff;
}
.store-header__logo {
  object-fit: contain;
}
.store-header__initials {
  display: grid;
  place-items: center;
  background: rgb(255 255 255 / 18%);
  font-weight: 700;
  font-size: 20px;
}
.store-header__text {
  flex: 1;
  min-width: 0;
}
.store-header__name {
  margin: 0;
  font-size: 20px;
  overflow-wrap: anywhere;
}
.store-header__description {
  margin: 2px 0 0;
  font-size: var(--enc-body-size, 16px);
  overflow-wrap: anywhere;
}
.store-header__menu {
  flex: none;
  width: var(--enc-control-height, 48px);
  height: var(--enc-control-height, 48px);
  display: grid;
  place-items: center;
  border: 1px solid rgb(255 255 255 / 60%);
  border-radius: var(--enc-radius-card);
  background: transparent;
  color: inherit;
  cursor: pointer;
}
.store-header__cover {
  display: block;
  width: 100%;
  max-height: 200px;
  object-fit: cover;
}
.store-header__talk {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: var(--enc-control-height, 48px);
  margin: 12px 16px 0;
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
