<script setup lang="ts">
/**
 * StoreHeader is the top of the store page: the brand band with the logo (or
 * the store's initials), the name, the short description, "Falar com a loja"
 * and the menu button, and under it the cover photo when the store has one.
 * The store name and description are shown as text, never as HTML.
 *
 * Without a `tone` the page is Padrão: the band takes the owner's colour and
 * "Falar com a loja" sits under it. A `tone` means a styled page (ADR 0036):
 * the band lines up with the 1200 px content, "Falar com a loja" moves inside
 * it, and the fill is the frame's `--store-header-bg`. 'graphite' (Custom,
 * Esportiva) keeps the owner's colour as a decorative bar and the initials
 * tile; 'brand' (Clássica) is the owner's colour itself with a white tile. The
 * name takes the style's display face (`--store-display-font`, inherited when
 * there is none). The header is its own size container, so it holds nothing
 * fixed: the menu is its sibling.
 */
import type { PaletteColour } from '@encomendo/api'
import { IconBrandWhatsapp, IconMenu2 } from '@tabler/icons-vue'
import { computed } from 'vue'

import { initials, safeUrl, safeWhatsappUrl } from '../format'
import { brandStyle } from '../palette'

const props = withDefaults(
  defineProps<{
    name: string
    /** colour is the store's swatch. Left out, the band takes `--enc-brand` from an ancestor (see `brandStyle`). */
    colour?: PaletteColour
    description?: string
    /** logoUrl is the logo's `/api/v1/store/photos/{id}` URL. */
    logoUrl?: string
    coverUrl?: string
    /** whatsappUrl is the `wa.me` link the API sends; without it, "Falar com a loja" is not shown. */
    whatsappUrl?: string
    /** tone is a styled page's band fill: the owner's colour, or graphite with the colour as an accent. Left out, the page is Padrão. */
    tone?: 'brand' | 'graphite'
  }>(),
  { colour: undefined, description: undefined, logoUrl: undefined, coverUrl: undefined, whatsappUrl: undefined, tone: undefined },
)

defineEmits<{ menu: [] }>()

const band = computed(() => (props.colour === undefined ? undefined : brandStyle(props.colour)))
const logo = computed(() => safeUrl(props.logoUrl))
const cover = computed(() => safeUrl(props.coverUrl))
const whatsapp = computed(() => safeWhatsappUrl(props.whatsappUrl))
const styled = computed(() => props.tone !== undefined)
</script>

<template>
  <header
    class="store-header"
    :class="[`store-header--${tone ?? 'brand'}`, { 'store-header--styled': styled }]"
  >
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
      <a
        v-if="whatsapp && styled"
        class="store-header__talk store-header__talk--band"
        :href="whatsapp"
        target="_blank"
        rel="noopener noreferrer"
      >
        <IconBrandWhatsapp
          :size="20"
          aria-hidden="true"
        />
        <span class="store-header__talk-words">Falar com a loja</span>
      </a>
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
      v-if="whatsapp && !styled"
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
.store-header {
  container: store-header / inline-size;
}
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
  font-family: var(--store-display-font, inherit);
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

/* A styled page: the band lines up with the 1200 px content and holds "Falar com a loja". */
.store-header--styled .store-header__band {
  min-height: 64px;
  box-sizing: border-box;
  padding-block: 8px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  background: var(--store-header-bg, var(--enc-brand, var(--enc-primary)));
  color: var(--store-header-ink, #fff);
}
.store-header--styled .store-header__logo,
.store-header--styled .store-header__initials {
  width: 48px;
  height: 48px;
}
.store-header--styled .store-header__name {
  font-size: 26px;
  line-height: 1.1;
}
/* Graphite: the owner's colour is an accent only, white text keeps 4.5:1 on the band (roles.ts). */
.store-header--graphite .store-header__band {
  background: var(--store-header-bg, #1b1d20);
}
.store-header--graphite .store-header__initials {
  background: var(--enc-brand, transparent);
}
.store-header--graphite .store-header__name::after {
  content: '';
  display: block;
  width: 40px;
  height: 3px;
  margin-top: 4px;
  background: var(--enc-brand, currentcolor);
}
.store-header__talk--band {
  flex: none;
  margin: 0;
  border-color: rgb(255 255 255 / 60%);
  background: transparent;
  color: inherit;
}
/* A phone keeps the band to one row: the link shows its icon, its words stay its name. */
@container store-header (max-width: 640px) {
  .store-header--styled .store-header__name {
    font-size: 22px;
  }
  .store-header__talk--band {
    justify-content: center;
    width: var(--enc-control-height, 48px);
    padding: 0;
  }
  .store-header__talk-words {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
}
</style>
