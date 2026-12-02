<script setup lang="ts">
/**
 * PortalPreview is the store page as clients would see it, drawn by the same
 * code as the store app (`@encomendo/storefront`): StoreFrame, StoreHeader and
 * StoreHome, which picks the composition of the drafted style (Padrão when
 * there is none). It shows the published catalog under the form as it stands,
 * saved or not. It is a picture, named as an image: nothing in it can be
 * clicked or reached with the keyboard, so a "Falar com a loja" in it never
 * leaves the builder, and the events of StoreHome are not listened to.
 *
 * `device` 'phone' is a 390 px frame. 'desktop' is a 1280 px logical page
 * scaled with CSS `zoom` to the width the frame has, so the compositions'
 * container queries see 1280 px and lay out as on a desktop. There is no cart
 * bar here (it is fixed to the window in the store app): the wide
 * compositions show the order in their own column, empty.
 */
import type { StoreCatalog, StorePage } from '@encomendo/api'
import { presentationFor, StoreFrame, StoreHeader, StoreHome, type HomeCart, type HomeLinks } from '@encomendo/storefront'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

const props = defineProps<{
  page: StorePage
  catalog: StoreCatalog
  device: 'phone' | 'desktop'
}>()

/** desktopWidth is the logical width of the desktop picture, in CSS pixels. */
const desktopWidth = 1280

const catalogState = { loading: false, error: null }
// "Ver tudo": the whole catalog shows under the question, whatever the client would have answered.
const fits = { selected: null, answered: true, nothingForSelected: false }
const cart: HomeCart = { quantities: {}, readyNow: {}, quote: null, quoting: false, count: 0 }
const links: HomeLinks = { kits: '#', build: '#', order: '#' }

const frame = ref<HTMLElement | null>(null)
const zoom = ref(1)
let observer: ResizeObserver | undefined

const style = computed(() => presentationFor(props.page.presentationKey))
const stageStyle = computed(() => (props.device === 'desktop' ? { width: `${desktopWidth}px`, '--preview-zoom': String(zoom.value) } : undefined))

onMounted(() => {
  // jsdom has no ResizeObserver: the picture then stays at full size.
  if (frame.value === null || typeof ResizeObserver === 'undefined') return
  observer = new ResizeObserver((entries) => {
    const width = entries[0]?.contentRect.width ?? 0
    if (width > 0) zoom.value = Math.min(1, width / desktopWidth)
  })
  observer.observe(frame.value)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <div class="preview">
    <p class="hint">
      Prévia: mostra só o que está marcado No portal.
    </p>
    <!-- A picture of the page: its content is inert, so it is named as an image instead of being read as controls. -->
    <div
      ref="frame"
      class="frame"
      :class="`frame--${device}`"
      role="img"
      aria-label="Prévia da página da loja"
    >
      <div
        class="stage"
        :class="`stage--${device}`"
        :style="stageStyle"
        inert
      >
        <StoreFrame
          class="screen"
          :presentation-key="page.presentationKey"
          :colour="page.colour"
        >
          <StoreHeader
            :name="page.name"
            :description="style ? undefined : page.info?.description"
            :logo-url="page.logo?.url"
            :cover-url="style ? undefined : page.cover?.url"
            :whatsapp-url="page.whatsappUrl"
            :tone="style?.header"
          />
          <main
            class="main"
            :class="{ 'main--styled': style !== undefined }"
          >
            <StoreHome
              :page="page"
              :catalog="catalog"
              :catalog-state="catalogState"
              :fits="fits"
              view="home"
              :cart="cart"
              :links="links"
              tracking-host=""
            />
          </main>
        </StoreFrame>
      </div>
    </div>
  </div>
</template>

<style scoped>
.preview {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.frame {
  height: 720px;
  max-height: 100%;
  overflow: auto;
  background: var(--enc-ground);
}
.frame--phone {
  box-sizing: content-box;
  margin-inline: auto;
  width: 390px;
  max-width: 100%;
  border: 8px solid var(--enc-ink);
  border-radius: 24px;
}
.frame--desktop {
  box-sizing: border-box;
  width: 100%;
  border: 2px solid var(--enc-ink);
  border-radius: 8px;
}
.stage {
  display: flex;
  flex-direction: column;
  min-height: 100%;
  pointer-events: none;
}
/* The desktop page is laid out at 1280 px and zoomed down to the frame, so its container queries see 1280. */
.stage--desktop {
  zoom: var(--preview-zoom, 1);
  min-height: calc(100% / var(--preview-zoom, 1));
}
.screen {
  flex: 1;
  font-size: 16px;
}
.main {
  box-sizing: border-box;
  max-width: 720px;
  margin: 0 auto;
  padding: 16px;
}
/* A styled home lays out its own column and its full-width hero, as in the store app. */
.main--styled {
  max-width: none;
  padding: 0;
}
@media (max-width: 640px) {
  .frame--phone {
    width: 100%;
    height: auto;
    border-width: 4px;
    border-radius: 16px;
  }
}
</style>
