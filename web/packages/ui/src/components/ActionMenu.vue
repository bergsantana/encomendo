<script setup lang="ts">
/**
 * ActionMenu is the one secondary button that holds a screen's less common
 * actions ("Mais ações"). It is a disclosure, not an ARIA menu: the button
 * says whether the panel is open (`aria-expanded`, `aria-controls`) and the
 * panel is a short list of the slotted buttons and links, which stay ordinary
 * buttons and links for the keyboard and for screen readers. It closes on
 * Escape (focus goes back to the button), on a click outside, and after an
 * item is chosen. Put quiet `BaseButton`s or links in the slot; the slot also
 * gets a `close` function for an item that needs to close the panel by hand.
 * On a desktop the panel floats under the button; on a phone it sits in the
 * flow under it, full width, so nothing covers the page.
 */
import { onBeforeUnmount, ref, useId, watch } from 'vue'

import BaseButton from './BaseButton.vue'

defineProps<{
  /** label is the button's pt-BR text. */
  label: string
  /**
   * ariaLabel is the button's accessible name when the visible label is not
   * enough alone, such as a "Mais ações" repeated on every row of a list. The
   * visible text stays `label`.
   */
  ariaLabel?: string
}>()

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const trigger = ref<InstanceType<typeof BaseButton> | null>(null)
const panelId = useId()

function close(): void {
  open.value = false
}

function focusTrigger(): void {
  const button = trigger.value?.$el
  if (button instanceof HTMLElement) button.focus()
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape') return
  close()
  focusTrigger()
}

function onOutsideClick(event: MouseEvent): void {
  if (event.target instanceof Node && root.value?.contains(event.target)) return
  close()
}

/** onPanelClick closes the panel once a button or link in it was chosen; a click on its blank space leaves it open. */
function onPanelClick(event: MouseEvent): void {
  if (event.target instanceof Element && event.target.closest('button, a') !== null) close()
}

function stopListening(): void {
  document.removeEventListener('keydown', onKeydown)
  document.removeEventListener('click', onOutsideClick)
}

watch(open, (isOpen) => {
  stopListening()
  if (!isOpen) return
  document.addEventListener('keydown', onKeydown)
  document.addEventListener('click', onOutsideClick)
})

onBeforeUnmount(stopListening)
</script>

<template>
  <div
    ref="root"
    class="enc-action-menu"
  >
    <BaseButton
      ref="trigger"
      class="enc-action-menu__button"
      :aria-label="ariaLabel"
      :aria-expanded="open"
      :aria-controls="panelId"
      @click="open = !open"
    >
      {{ label }}
    </BaseButton>
    <div
      v-if="open"
      :id="panelId"
      class="enc-action-menu__panel"
      @click="onPanelClick"
    >
      <slot :close="close" />
    </div>
  </div>
</template>

<style scoped>
.enc-action-menu {
  position: relative;
  display: inline-block;
}
.enc-action-menu__panel {
  position: absolute;
  top: calc(100% + var(--enc-space-1));
  right: 0;
  /* Below BaseDialog (z-index 10): a dialog opened from an item covers the panel. */
  z-index: 5;
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  /* As wide as its longest label, so a label stays on one line; a long hint wraps at the cap. */
  width: max-content;
  min-width: 220px;
  max-width: min(320px, 90vw);
  padding: var(--enc-space-1);
  border: 1px solid var(--enc-hairline);
  border-radius: 8px;
  background: var(--enc-surface);
  /* The floating-layer shadow of DESIGN.md; no token carries it yet. */
  box-shadow: 0 4px 24px rgb(27 29 32 / 20%);
}
.enc-action-menu__panel :deep(button),
.enc-action-menu__panel :deep(a) {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  min-height: var(--enc-control-height, 32px);
  padding: 0 var(--enc-space-3);
  border: 1px solid transparent;
  border-radius: var(--enc-radius-card);
  background: transparent;
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
  transition: background-color var(--enc-duration, 120ms) var(--enc-ease, ease-out);
}
.enc-action-menu__panel :deep(button:hover:not(:disabled)),
.enc-action-menu__panel :deep(a:hover) {
  background: var(--enc-hover);
}
.enc-action-menu__panel :deep(button:disabled) {
  cursor: not-allowed;
  opacity: 0.5;
}

/* Phone: the button and the panel take the row; the panel is in the flow, with no shadow. */
@media (max-width: 640px) {
  .enc-action-menu {
    display: block;
  }
  .enc-action-menu__button {
    width: 100%;
  }
  .enc-action-menu__panel {
    position: static;
    width: auto;
    min-width: 0;
    max-width: none;
    margin-top: var(--enc-space-1);
    box-shadow: none;
  }
}
</style>
