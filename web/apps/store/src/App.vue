<script setup lang="ts">
/**
 * App boots the right screen for the host: a store page (with its header,
 * the cart bar and the routes), the client area on `conta`, or a not-found
 * page. The store page sits in a StoreFrame: the brand colour the owner
 * picked (only the header band and the main button take it) and, when the
 * page has a style, its colour roles and display face (ADR 0036). Tracking,
 * Entrar and Minhas encomendas open even while the page is not published.
 *
 * A styled page gets the style's header tone; the cover and the description
 * move to the style's hero, so the header leaves them out. Its home runs the
 * full width (the style keeps its own content column), and from 1120 px the
 * cart bar is hidden there because the order column tells the order. The cart
 * bar and every sheet stay outside any size container, or they would clip.
 *
 * The owner's appearance settings (ADR 0037) arrive on the page: the theme on
 * the frame, the header's links and cart on StoreHeader, and the footer after
 * `main` on every screen of a published store. A header link opens a section
 * through `useSectionNavigation`: a route for Kits prontos and Monte o seu,
 * a scroll with focus for the rest.
 *
 * A published store that takes no order through its page (its Asaas account
 * is not approved, ADR 0048) says so in a quiet notice under the header, on
 * the screens where a client orders.
 */
import { CartBar, minimumWords, presentationFor, StoreFooter, StoreFrame, StoreHeader } from '@encomendo/storefront'
import { computed, provide, ref, watch, type ComponentPublicInstance } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import NotTakingOrdersNotice from './components/NotTakingOrdersNotice.vue'
import ConsentBar from './features/medicao/ConsentBar.vue'
import { useMeasurementStore } from './features/medicao/store'
import { useElementHeight, useScrollClearance } from './features/medicao/useElementHeight'
import type { Site } from './site'
import { useSectionNavigation } from './sectionNavigation'
import { siteKey } from './siteContext'
import { useCartStore } from './stores/cart'
import { usePageStore } from './stores/page'
import { useShippingStore } from './stores/shipping'
import StoreMenu from './views/StoreMenu.vue'

const props = defineProps<{ site: Site }>()

provide(siteKey, props.site)

const page = usePageStore()
const cart = useCartStore()
const shipping = useShippingStore()
const measurement = useMeasurementStore()
const route = useRoute()
const router = useRouter()
const menuOpen = ref(false)
const sections = useSectionNavigation()
const cartBar = ref<ComponentPublicInstance | null>(null)
const cartBarHeight = useElementHeight(cartBar)
/** consentHeight is the measuring notice's height, so the end of the page keeps clear of it. */
const consentHeight = ref(0)

if (props.site.kind === 'store') {
  void page.load(props.site.slug)
  shipping.open(props.site.slug)
  void cart.open(props.site.slug)
}

if (props.site.kind === 'account') document.title = 'Encomendo'

const open = computed(() => route.meta.anyStatus === true)
const home = computed(() => route.name === 'home')
const style = computed(() => presentationFor(page.page?.presentationKey))
const unpublished = computed(() => page.status === 'unpublished' && !open.value)
const notFound = computed(() => page.status === 'not_found' && !open.value)
/** orderNotice says the page shows "Esta loja ainda não recebe pedidos pelo site." under the header: where a client orders, never on tracking, the confirmation or the client area (ADR 0048). */
const orderNotice = computed(() => !page.takesOrders && !unpublished.value && route.meta.noNotice !== true)
/** headerConfigured says the owner set up the header; its band then has no description, so links and cart have room. */
const headerConfigured = computed(() => page.page?.header !== undefined)
const sectionHrefs = computed(() => sections.hrefs())
const showBar = computed(() => route.meta.cartBar === true && cart.count > 0 && cart.quote !== null && !page.needsFits)
// A focused field scrolls clear of the notice (and the cart bar under it), which on a phone with the keyboard open could otherwise cover it.
useScrollClearance(computed(() => (consentHeight.value > 0 ? consentHeight.value + (showBar.value ? cartBarHeight.value : 0) : 0)))
/** footerShown says the page draws its footer after `main`. */
const footerShown = computed(() => page.page?.footer !== undefined && !unpublished.value)
/** measures says the store measures its Meta ads: the page asks, and keeps "Preferências de privacidade" at its foot (ADR 0043). */
const measures = computed(() => page.page?.measuresAds === true)
/** legalShown says the foot carries "Privacidade" and "Preferências de privacidade", whether or not the owner drew a Rodapé. */
const legalShown = computed(() => !unpublished.value && (page.page?.privacyNotice === true || measures.value))
/** footerDrawn says something is drawn after `main`: the owner's footer, or only the legal line. */
const footerDrawn = computed(() => footerShown.value || legalShown.value)
/** styledHome is a styled page's home: full width, with the order column on a wide screen. */
const styledHome = computed(() => style.value !== undefined && home.value && !unpublished.value)

// A remembered "Aceitar" keeps the arrival only once the page says the store measures (ADR 0043).
watch(measures, (on) => on && measurement.keepArrival(), { immediate: true })
watch(
  () => page.page?.name,
  (name) => {
    if (name !== undefined) document.title = name
  },
)
watch(
  () => route.fullPath,
  () => {
    menuOpen.value = false
  },
)
</script>

<template>
  <main
    v-if="site.kind === 'unknown'"
    class="plain"
  >
    <h1>Loja não encontrada.</h1>
    <RouterLink :to="{ name: 'minhas-encomendas' }">
      Ir para Minhas encomendas
    </RouterLink>
  </main>

  <main
    v-else-if="site.kind === 'account'"
    class="plain"
  >
    <h1 class="plain__brand">
      Encomendo
    </h1>
    <RouterView />
  </main>

  <main
    v-else-if="page.status === 'idle' || page.status === 'loading'"
    class="plain"
  >
    <p role="status">
      Carregando a loja…
    </p>
  </main>

  <main
    v-else-if="notFound"
    class="plain"
  >
    <h1>Loja não encontrada.</h1>
    <RouterLink :to="{ name: 'minhas-encomendas' }">
      Ir para Minhas encomendas
    </RouterLink>
  </main>

  <main
    v-else-if="page.status === 'failed' && !open"
    class="plain"
  >
    <p role="alert">
      {{ page.error }}
    </p>
    <button
      type="button"
      class="plain__retry"
      @click="page.retry()"
    >
      Tentar de novo
    </button>
  </main>

  <RouterView v-else-if="page.page === null" />

  <StoreFrame
    v-else
    class="store"
    :class="{ 'store--bar': showBar && footerDrawn, 'store--bar-aside': styledHome }"
    :presentation-key="page.page.presentationKey"
    :colour="page.page.colour"
    :theme="page.page.theme"
  >
    <StoreHeader
      :name="page.page.name"
      :description="home && !style && !headerConfigured ? page.page.info?.description : undefined"
      :logo-url="page.page.logo?.url"
      :cover-url="home && !style ? page.page.cover?.url : undefined"
      :whatsapp-url="page.page.whatsappUrl"
      :tone="style?.header"
      :header="route.meta.plainHeader === true ? undefined : page.page.header"
      :cart-count="cart.count"
      :cart-href="router.resolve('/pedido').href"
      :section-hrefs="sectionHrefs"
      @menu="menuOpen = !menuOpen"
      @cart="router.push('/pedido')"
      @section="sections.go"
    />
    <NotTakingOrdersNotice
      v-if="orderNotice"
      :whatsapp-url="page.page.whatsappUrl"
    />
    <StoreMenu
      v-if="menuOpen"
      :tracking="page.sections.tracking"
      @close="menuOpen = false"
    />
    <ConsentBar
      v-if="measures"
      :quiet="route.meta.noNotice === true"
      :bottom="showBar ? cartBarHeight : 0"
      @height="consentHeight = $event"
    />
    <main
      class="store__main"
      :class="{ 'store__main--bar': showBar, 'store__main--styled-home': styledHome }"
    >
      <section
        v-if="unpublished"
        class="plain"
      >
        <h2>Loja em preparação. Volte em breve.</h2>
      </section>
      <RouterView v-else />
    </main>
    <StoreFooter
      v-if="footerDrawn"
      :footer="footerShown ? page.page.footer : undefined"
      :name="page.page.name"
      :logo-url="page.page.logo?.url"
      :brand="page.page.header?.brand"
      :privacy-href="legalShown && page.page.privacyNotice ? '/privacidade' : undefined"
      :preferences="legalShown && measures"
      @preferences="measurement.change()"
      @privacy="router.push('/privacidade')"
    />
    <CartBar
      v-if="showBar && cart.quote"
      ref="cartBar"
      :count="cart.count"
      :total="cart.quote.total"
      :words="page.words"
      :ready-by="cart.quote.readyBy"
      :updating="cart.quoting"
      :no-deposit-due="cart.quote.noDepositDue"
      :checkout="cart.quote.checkout !== undefined"
      :minimum-words="minimumWords(cart.quote)"
      :class="{ 'store__bar--aside': styledHome }"
      @open="router.push('/pedido')"
    />
    <div
      v-if="consentHeight > 0"
      class="store__consent-room"
      aria-hidden="true"
      :style="{ height: `${consentHeight}px` }"
    />
  </StoreFrame>
</template>

<style scoped>
.plain {
  max-width: 560px;
  margin: 0 auto;
  padding: 24px 16px;
}
.plain__brand {
  margin: 0 0 16px;
  font-size: 1rem;
  color: var(--enc-ink-secondary);
}
.plain__retry {
  min-height: var(--enc-control-height);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
}
/* The style's ground is the frame's own background: a short page (Loja em preparação) still fills the window. */
.store {
  box-sizing: border-box;
  min-height: 100vh;
  min-height: 100dvh;
}
/* The footer comes after `main`, so its bottom needs the bar's room too, or the fixed bar covers it. */
.store--bar {
  padding-bottom: 96px;
}
.store__main {
  box-sizing: border-box;
  max-width: 720px;
  margin: 0 auto;
  padding: 16px;
}
/* The bar is fixed at the bottom: leave room so it never covers the last card. */
.store__main--bar {
  padding-bottom: 96px;
}
/* A styled home lays out its own column and its full-width hero. */
.store__main--styled-home {
  max-width: none;
  padding: 0;
}
.store__main--styled-home.store__main--bar {
  padding-bottom: 112px;
}
/*
 * From 1100 px of container the styled home shows the order in its own
 * column, so the bar steps aside. The media query starts at 1120 px: the
 * container is the window less a classic scrollbar (up to about 17 px), and
 * between the two the page shows both rather than neither.
 */
@media (min-width: 1120px) {
  .store__bar--aside {
    display: none;
  }
  .store__main--styled-home.store__main--bar {
    padding-bottom: 0;
  }
  .store--bar.store--bar-aside {
    padding-bottom: 0;
  }
}
</style>
