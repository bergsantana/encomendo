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
 *
 * With a `header` ("Cabeçalho", ADR 0037) the band also follows the owner's
 * choice of brand (logo and name, the logo, or the name), shows up to three
 * links to sections of the page and the cart as an icon, an icon with words
 * or words. A link or the cart is a real link that emits `section` or `cart`
 * on a plain click (the cart is a button when no `cartHref` is given, as in
 * the editor's preview). The cart, "Falar com a loja" and the menu are one
 * right-aligned group that never breaks across rows. Up to 900 px of the
 * header's container the links scroll sideways in a second row, so nothing
 * overlaps (the links also scroll inside their own box on a wider band); on a
 * phone (640 px or less) "Falar com a loja" keeps only its icon, and below
 * 480 px an icon with words and a text cart keep only the icon, their words
 * staying the accessible name. Without `header` the band is exactly the one
 * every store had. The band reads `--store-header-bg` and
 * `--store-header-ink`, so a theme colours Padrão's header too.
 */
import type { HeaderBrand, PaletteColour, SectionTarget, StorePageHeader } from '@encomendo/api'
import { IconBrandWhatsapp, IconMenu2, IconShoppingCart } from '@tabler/icons-vue'
import { computed } from 'vue'

import { defaultCartLabel, sectionAnchors } from '../appearance/targets'
import { initials, safeUrl, safeWhatsappUrl } from '../format'
import { brandStyle } from '../palette'
import { plainClick } from '../presentations/homeContract'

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
    /** header is "Cabeçalho": brand, links and cart. Left out, the header is today's. */
    header?: StorePageHeader
    /** cartCount is how many items the cart holds; the cart shows it when above zero. */
    cartCount?: number
    /** cartHref is the order summary's route, so the cart stays a real link. Left out, the cart is a button. */
    cartHref?: string
    /** sectionHrefs are the hrefs of each section target, so a link opens in a new tab too. Left out, a link goes to the section's anchor on the page. */
    sectionHrefs?: Partial<Record<SectionTarget, string>>
  }>(),
  {
    colour: undefined,
    description: undefined,
    logoUrl: undefined,
    coverUrl: undefined,
    whatsappUrl: undefined,
    tone: undefined,
    header: undefined,
    cartCount: 0,
    cartHref: undefined,
    sectionHrefs: undefined,
  },
)

const emit = defineEmits<{
  menu: []
  /** cart is a plain click on the header's cart. */
  cart: []
  /** section is a plain click on a header link; the app scrolls to it or opens its route. */
  section: [target: SectionTarget]
}>()

const band = computed(() => (props.colour === undefined ? undefined : brandStyle(props.colour)))
const logo = computed(() => safeUrl(props.logoUrl))
const cover = computed(() => safeUrl(props.coverUrl))
const whatsapp = computed(() => safeWhatsappUrl(props.whatsappUrl))
const styled = computed(() => props.tone !== undefined)

const brand = computed<HeaderBrand>(() => props.header?.brand ?? 'logo_name')
/** showLogo: the logo's own picture, when the brand takes it and there is one. */
const showLogo = computed(() => brand.value !== 'name' && logo.value !== undefined)
/** showInitials: today's tile for a store with no logo; the owner's "só nome" and "só logo" leave it out. */
const showInitials = computed(() => brand.value === 'logo_name' && logo.value === undefined)
/** showName: "só logo" with a logo keeps the name for screen readers only; with no logo it shows the name. */
const showName = computed(() => brand.value !== 'logo' || logo.value === undefined)
const links = computed(() => props.header?.links ?? [])
const cartDisplay = computed(() => props.header?.cart)
const cartLabel = computed(() => (props.header?.cartLabel ?? '').trim() || defaultCartLabel)
const countWords = computed(() => `${props.cartCount} ${props.cartCount === 1 ? 'item' : 'itens'}`)

function hrefFor(target: SectionTarget): string {
  return props.sectionHrefs?.[target] ?? `#${sectionAnchors[target]}`
}

function follow(event: MouseEvent, target: SectionTarget): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('section', target)
}

function followCart(event: MouseEvent): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('cart')
}
</script>

<template>
  <header
    class="store-header"
    :class="[`store-header--${tone ?? 'brand'}`, { 'store-header--styled': styled, 'store-header--nav': header !== undefined }]"
    data-edit-group="cabecalho"
  >
    <div
      class="store-header__band"
      :style="band"
    >
      <img
        v-if="showLogo"
        class="store-header__logo"
        :src="logo"
        :alt="showName ? `Logo de ${name}` : ''"
      >
      <span
        v-else-if="showInitials"
        class="store-header__initials"
        aria-hidden="true"
      >{{ initials(name) }}</span>
      <div class="store-header__text">
        <h1
          class="store-header__name"
          :class="{ 'enc-visually-hidden': !showName }"
        >
          {{ name }}
        </h1>
        <p
          v-if="description && showName"
          class="store-header__description"
        >
          {{ description }}
        </p>
      </div>
      <nav
        v-if="links.length > 0"
        class="store-header__links"
        aria-label="Seções da loja"
      >
        <ul>
          <!-- The owner may point two links at the same section with the same words, so the position is the key. -->
          <li
            v-for="(link, index) in links"
            :key="index"
          >
            <a
              class="store-header__link"
              :href="hrefFor(link.target)"
              @click="follow($event, link.target)"
            >{{ link.label }}</a>
          </li>
        </ul>
      </nav>
      <div class="store-header__actions">
        <component
          :is="cartHref === undefined ? 'button' : 'a'"
          v-if="cartDisplay"
          class="store-header__cart"
          :class="`store-header__cart--${cartDisplay}`"
          v-bind="cartHref === undefined ? { type: 'button' } : { href: cartHref }"
          @click="followCart"
        >
          <IconShoppingCart
            class="store-header__cart-icon"
            :size="24"
            aria-hidden="true"
          />
          <span :class="cartDisplay === 'icon' ? 'enc-visually-hidden' : 'store-header__cart-words'">{{ cartLabel }}</span>
          <span
            v-if="cartCount > 0"
            class="store-header__count enc-number"
            aria-hidden="true"
          >{{ cartCount }}</span>
          <span
            v-if="cartCount > 0"
            class="enc-visually-hidden"
          >, {{ countWords }}</span>
        </component>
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
    </div>
    <img
      v-if="cover"
      class="store-header__cover"
      :src="cover"
      alt=""
      data-edit-group="banner"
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
  --header-bg: var(--store-header-bg, var(--enc-brand, var(--enc-primary)));
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  background: var(--header-bg);
  color: var(--store-header-ink, var(--store-white, #fff));
}
.store-header__logo,
.store-header__initials {
  flex: none;
  width: 56px;
  height: 56px;
  border-radius: var(--enc-radius-card);
  background: var(--store-white, #fff);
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
  border: 1px solid color-mix(in srgb, currentcolor 60%, transparent);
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

/*
 * The links: centred between the brand and the actions on a wide band. The nav
 * scrolls sideways when they do not fit, so they never run over the cart.
 */
.store-header__links {
  flex: 1 1 auto;
  min-width: 0;
  overflow-x: auto;
  overscroll-behavior-x: contain;
  scrollbar-width: thin;
}
.store-header__links ul {
  display: flex;
  flex-wrap: nowrap;
  justify-content: center;
  width: max-content;
  min-width: 100%;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.store-header__link {
  display: flex;
  align-items: center;
  min-height: 44px;
  padding: 0 12px;
  border-radius: var(--enc-radius-card);
  color: inherit;
  font-weight: 600;
  white-space: nowrap;
  text-decoration: none;
}
.store-header__link:hover {
  text-decoration: underline;
  text-underline-offset: 4px;
}
/* The ring is drawn inside, so the scrolling row never clips it. */
.store-header__link:focus-visible {
  outline-offset: -2px;
}
.store-header--nav .store-header__text {
  flex: 0 1 auto;
}

/* The cart, "Falar com a loja" and the menu are one right-aligned group that never breaks across rows. */
.store-header__actions {
  display: flex;
  flex: none;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
  margin-inline-start: auto;
}
/* A text cart is words on a wide band; its icon is for the phone (below). */
.store-header__cart--text .store-header__cart-icon {
  display: none;
}

/* The cart: a bordered control the size of the menu button; its count is a badge in the ink colour. */
.store-header__cart {
  position: relative;
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  box-sizing: border-box;
  min-width: var(--enc-control-height, 48px);
  min-height: var(--enc-control-height, 48px);
  padding: 0 12px;
  border: 1px solid color-mix(in srgb, currentcolor 60%, transparent);
  border-radius: var(--enc-radius-card);
  background: transparent;
  color: inherit;
  font: inherit;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}
.store-header__cart--text {
  padding: 0 16px;
}
.store-header__count {
  display: inline-grid;
  place-items: center;
  min-width: 22px;
  height: 22px;
  padding: 0 6px;
  box-sizing: border-box;
  border-radius: 11px;
  background: currentcolor;
  font-size: 13px;
  line-height: 1;
}
/* The number sits in the band's own colour on the badge, so it reads on any theme. */
.store-header__cart .store-header__count {
  color: var(--header-bg);
}
.store-header__cart--icon .store-header__count {
  position: absolute;
  top: -8px;
  right: -8px;
}

/* A styled page: the band lines up with the 1200 px content and holds "Falar com a loja". */
.store-header--styled .store-header__band {
  min-height: 64px;
  box-sizing: border-box;
  padding-block: 8px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  --header-bg: var(--store-header-bg, var(--enc-brand, var(--enc-primary)));
  background: var(--header-bg);
  color: var(--store-header-ink, var(--store-white, #fff));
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
  --header-bg: var(--store-header-bg, var(--store-graphite, #1b1d20));
  background: var(--header-bg);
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
  border-color: color-mix(in srgb, currentcolor 60%, transparent);
  background: transparent;
  color: inherit;
}
/*
 * Links in a second row up to 900 px: the first row is the brand and the
 * actions (cart, "Falar com a loja", menu), the links scroll sideways under
 * them, never over the logo or the cart.
 */
@container store-header (max-width: 900px) {
  .store-header--nav .store-header__band {
    flex-wrap: wrap;
    row-gap: 4px;
  }
  /* The name keeps a readable width: when the actions leave no room, it wraps to its own row rather than breaking letter by letter. */
  .store-header--nav .store-header__text {
    flex: 1 1 96px;
  }
  .store-header__links {
    order: 10;
    flex: 1 0 100%;
    margin-inline: -4px;
  }
  .store-header__links ul {
    justify-content: flex-start;
  }
}
/*
 * A phone: "Falar com a loja" shows its icon (its words stay its name) and
 * the cart is as small as its look allows, so the first row holds the logo,
 * the name and the three controls.
 */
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
/*
 * Below 480 px an icon with words keeps the icon and a text cart becomes the
 * icon too; the words stay the accessible name, so the row of controls fits a
 * 390 px phone.
 */
@container store-header (max-width: 479px) {
  .store-header__cart--icon_text .store-header__cart-words,
  .store-header__cart--text .store-header__cart-words {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .store-header__cart--text .store-header__cart-icon {
    display: block;
  }
  .store-header__cart--icon_text,
  .store-header__cart--text {
    padding: 0;
  }
  .store-header__cart--icon_text .store-header__count,
  .store-header__cart--text .store-header__count {
    position: absolute;
    top: -8px;
    right: -8px;
  }
}
/* At 320 px the brand tile and the gaps shrink so the three controls still sit beside the name. */
@container store-header (max-width: 399px) {
  .store-header--nav .store-header__band {
    gap: 8px;
    padding-inline: 12px;
  }
  .store-header--nav .store-header__logo,
  .store-header--nav .store-header__initials {
    width: 40px;
    height: 40px;
  }
  .store-header--nav .store-header__text {
    flex-basis: 64px;
  }
  .store-header--nav .store-header__actions {
    gap: 8px;
  }
  .store-header--nav .store-header__links {
    margin-inline: -4px;
  }
}
</style>
