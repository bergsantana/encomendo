<script setup lang="ts">
/**
 * BottomNav is the phone's bottom navigation bar: the few places a thumb
 * goes all day (Hoje, Pedidos, Compras) and "Mais", which opens the same menu
 * drawer as the top bar's "Menu" button. DashboardLayout decides which slots
 * the role may open and when the bar is drawn; this component only draws them
 * and reports the "Mais" tap. It is not a floating layer, so it has no shadow:
 * a hairline on its top edge and, on the current slot, the Safety Yellow bar
 * (DESIGN.md, Navigation).
 */
import type { Component } from 'vue'
import { computed, useTemplateRef } from 'vue'
import { RouterLink } from 'vue-router'
import { IconDots } from '@encomendo/ui'

/** Slot is one place of the bar. `current` is true on its own screen and on the screens under it, such as an order under Pedidos. */
export interface Slot {
  label: string
  to: { name: string }
  icon: Component
  current: boolean
}

const props = defineProps<{
  slots: Slot[]
  /** drawerOpen is the state of the menu drawer, which "Mais" opens. */
  drawerOpen: boolean
}>()

const emit = defineEmits<{ more: [] }>()

/**
 * moreIsCurrent is true on a screen none of the slots covers (Estoque, Catálogo, Clientes): the menu is where the
 * person is, so "Mais" looks current. It is only a cue; "Mais" opens a menu and is not a page, so it never gets
 * `aria-current`.
 */
const moreIsCurrent = computed(() => props.slots.every((slot) => !slot.current))

const more = useTemplateRef<HTMLButtonElement>('more')

/** focusMore gives focus back to "Mais" when the drawer it opened closes. */
function focusMore(): void {
  more.value?.focus()
}
defineExpose({ focusMore })
</script>

<template>
  <nav
    class="bottom-nav"
    aria-label="Navegação principal"
    :inert="drawerOpen ? true : undefined"
  >
    <RouterLink
      v-for="slot in slots"
      :key="slot.label"
      :to="slot.to"
      class="bottom-nav__slot"
      :class="{ 'bottom-nav__slot--current': slot.current }"
      :aria-current="slot.current ? 'page' : undefined"
    >
      <component
        :is="slot.icon"
        :size="24"
        aria-hidden="true"
      />
      {{ slot.label }}
    </RouterLink>
    <button
      ref="more"
      type="button"
      class="bottom-nav__slot"
      :class="{ 'bottom-nav__slot--current': moreIsCurrent }"
      aria-controls="main-menu"
      :aria-expanded="drawerOpen"
      @click="emit('more')"
    >
      <IconDots
        :size="24"
        aria-hidden="true"
      />
      Mais
    </button>
  </nav>
</template>

<style scoped>
.bottom-nav {
  position: fixed;
  inset: auto 0 0;
  z-index: 5;
  box-sizing: border-box;
  display: flex;
  /* The layout sets the height with the safe area in it, so the page can leave exactly this much room. */
  height: var(--bottom-nav-height, 56px);
  padding-bottom: env(safe-area-inset-bottom, 0px);
  background: var(--enc-surface);
  border-top: 1px solid var(--enc-hairline);
}
.bottom-nav__slot {
  display: flex;
  flex: 1 1 0;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  min-width: 0;
  min-height: 48px;
  margin: 0;
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--enc-ink-secondary);
  font: inherit;
  font-size: 12px;
  font-weight: 600;
  line-height: 16px;
  text-decoration: none;
  cursor: pointer;
  transition: background-color var(--enc-duration, 120ms) var(--enc-ease, ease-out);
}
/* Wins over the admin's underlined, thicker-on-hover link rule. */
.bottom-nav__slot:hover {
  text-decoration: none;
}
.bottom-nav__slot:hover:not(.bottom-nav__slot--current) {
  background: var(--enc-hover);
}
.bottom-nav__slot:active:not(.bottom-nav__slot--current) {
  background: var(--enc-pressed);
}
/* Inset, so the global yellow ring is not clipped by the edge of the screen. */
.bottom-nav__slot:focus-visible {
  outline-offset: -4px;
}
.bottom-nav__slot--current {
  color: var(--enc-ink);
  font-weight: 700;
  box-shadow: inset 0 3px 0 var(--enc-accent);
}
</style>
