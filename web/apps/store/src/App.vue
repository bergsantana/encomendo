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
 */
import { CartBar, presentationFor, StoreFrame, StoreHeader } from '@encomendo/storefront'
import { computed, provide, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import type { Site } from './site'
import { siteKey } from './siteContext'
import { useCartStore } from './stores/cart'
import { usePageStore } from './stores/page'
import StoreMenu from './views/StoreMenu.vue'

const props = defineProps<{ site: Site }>()

provide(siteKey, props.site)

const page = usePageStore()
const cart = useCartStore()
const route = useRoute()
const router = useRouter()
const menuOpen = ref(false)

if (props.site.kind === 'store') {
  void page.load(props.site.slug)
  void cart.open(props.site.slug)
}

if (props.site.kind === 'account') document.title = 'Encomendo'

const open = computed(() => route.meta.anyStatus === true)
const home = computed(() => route.name === 'home')
const style = computed(() => presentationFor(page.page?.presentationKey))
const unpublished = computed(() => page.status === 'unpublished' && !open.value)
const notFound = computed(() => page.status === 'not_found' && !open.value)
const showBar = computed(() => route.meta.cartBar === true && cart.count > 0 && cart.quote !== null && !page.needsFits)
/** styledHome is a styled page's home: full width, with the order column on a wide screen. */
const styledHome = computed(() => style.value !== undefined && home.value && !unpublished.value)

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
    :presentation-key="page.page.presentationKey"
    :colour="page.page.colour"
  >
    <StoreHeader
      :name="page.page.name"
      :description="home && !style ? page.page.info?.description : undefined"
      :logo-url="page.page.logo?.url"
      :cover-url="home && !style ? page.page.cover?.url : undefined"
      :whatsapp-url="page.page.whatsappUrl"
      :tone="style?.header"
      @menu="menuOpen = !menuOpen"
    />
    <StoreMenu
      v-if="menuOpen"
      :tracking="page.sections.tracking"
      @close="menuOpen = false"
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
    <CartBar
      v-if="showBar && cart.quote"
      :count="cart.count"
      :total="cart.quote.total"
      :words="page.words"
      :ready-by="cart.quote.readyBy"
      :updating="cart.quoting"
      :class="{ 'store__bar--aside': styledHome }"
      @open="router.push('/pedido')"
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
  min-height: 100vh;
  min-height: 100dvh;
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
}
</style>
