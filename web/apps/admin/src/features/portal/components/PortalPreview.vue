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
 * Click to edit: a click on the picture finds the innermost part carrying
 * `data-edit-group` (header, banner, strip, catalog, footer) whose box holds
 * the point, and says `edit` with its group; the screen opens that group.
 * The line over the picture says so; hovering outlines the part and names it
 * under the picture. The picture stays inert and is not a control: a keyboard has the groups' tab list.
 * The boxes come from `getBoundingClientRect`, which follows the zoomed
 * desktop picture, so the point and the boxes share one coordinate system.
 *
 * `device` 'phone' is a 390 px frame. 'desktop' is a 1280 px logical page
 * scaled with CSS `zoom` to the width the frame has, so the compositions'
 * container queries see 1280 px and lay out as on a desktop. There is no cart
 * bar here (it is fixed to the window in the store app): the wide
 * compositions show the order in their own column, empty. The foot shows the
 * "Privacidade" link and "Preferências de privacidade" the page has; the
 * measuring notice does not open in the picture.
 */
import type { StoreCatalog, StorePage } from '@encomendo/api'
import { presentationFor, StoreFooter, StoreFrame, StoreHeader, StoreHome, type HomeCart, type HomeLinks } from '@encomendo/storefront'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

import { type EditGroup, editGroups, isEditGroup } from '../form'

const props = defineProps<{
  page: StorePage
  catalog: StoreCatalog
  device: 'phone' | 'desktop'
}>()

const emit = defineEmits<{
  /** edit is a click on a part of the picture: the group to open. */
  edit: [group: EditGroup]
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

const hovered = ref<EditGroup | null>(null)
let outlined: HTMLElement | null = null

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

/**
 * partAt is the innermost editable part under the point: of the parts whose
 * box holds it, the smallest (a part inside another is always the smaller).
 */
function partAt(x: number, y: number): { element: HTMLElement; group: EditGroup } | null {
  let found: { element: HTMLElement; group: EditGroup; area: number } | null = null
  for (const element of frame.value?.querySelectorAll<HTMLElement>('[data-edit-group]') ?? []) {
    const group = element.dataset.editGroup
    const box = element.getBoundingClientRect()
    if (!isEditGroup(group) || x < box.left || x > box.right || y < box.top || y > box.bottom) continue
    const area = box.width * box.height
    if (found === null || area <= found.area) found = { element, group, area }
  }
  return found
}

function outline(element: HTMLElement | null): void {
  if (outlined === element) return
  outlined?.removeAttribute('data-edit-hover')
  element?.setAttribute('data-edit-hover', '')
  outlined = element
}

function hover(event: MouseEvent): void {
  const part = partAt(event.clientX, event.clientY)
  outline(part?.element ?? null)
  hovered.value = part?.group ?? null
}

function leave(): void {
  outline(null)
  hovered.value = null
}

function edit(event: MouseEvent): void {
  const part = partAt(event.clientX, event.clientY)
  if (part !== null) emit('edit', part.group)
}
</script>

<template>
  <div class="preview">
    <p class="hint">
      Prévia: mostra só o que está marcado No portal. Clique em uma parte da prévia para editá-la.
    </p>
    <!--
      A picture of the page: its content is inert, so it is named as an image instead of being read as controls.
      The pointer handlers are an extra for the mouse and touch; the keyboard opens the same groups from the tab list.
    -->
    <div
      ref="frame"
      class="frame"
      :class="`frame--${device}`"
      role="img"
      aria-label="Prévia da página da loja"
      @click="edit"
      @mousemove="hover"
      @mouseleave="leave"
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
          :theme="page.theme"
        >
          <StoreHeader
            :name="page.name"
            :description="style || page.header !== undefined ? undefined : page.info?.description"
            :logo-url="page.logo?.url"
            :cover-url="style ? undefined : page.cover?.url"
            :whatsapp-url="page.whatsappUrl"
            :tone="style?.header"
            :header="page.header"
            :cart-count="0"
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
          <!-- The foot carries "Privacidade" and "Preferências de privacidade" under every style; the measuring notice itself is not drawn here (ADR 0043). -->
          <StoreFooter
            v-if="page.footer || page.privacyNotice || page.measuresAds"
            :footer="page.footer"
            :name="page.name"
            :logo-url="page.logo?.url"
            :brand="page.header?.brand"
            :privacy-href="page.privacyNotice ? '/privacidade' : undefined"
            :preferences="page.measuresAds === true"
          />
        </StoreFrame>
      </div>
    </div>
    <!-- Under the picture, where the pointer is: it names the part about to open. The line keeps its height when empty. -->
    <p class="hint hover">
      <span
        v-if="hovered"
        class="hovering"
      >Editar: {{ editGroups[hovered] }}</span>
    </p>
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
  /* As tall as the window leaves under the sheet's title and hints (about 210 px), never past 720 px or under 420 px. */
  height: min(720px, max(420px, calc(100dvh - 210px)));
  max-height: 100%;
  overflow: auto;
  background: var(--enc-ground);
}
.frame--phone {
  box-sizing: border-box;
  margin-inline: auto;
  /* 390 px of page and the 8 px bezel on each side. */
  width: 406px;
  max-width: 100%;
  border: 8px solid var(--enc-ink);
  border-radius: 24px;
}
.frame {
  cursor: pointer;
}
/* The hovered part is outlined inside its own box, so it is never cut by the frame; the name under the picture says it too. */
.frame :deep([data-edit-hover]) {
  outline: 3px solid var(--enc-accent);
  outline-offset: -3px;
}
.hover {
  min-height: 1.5em;
}
.hovering {
  color: var(--enc-ink);
  font-weight: 600;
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
