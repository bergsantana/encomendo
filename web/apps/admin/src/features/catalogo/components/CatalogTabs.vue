<script setup lang="ts">
/**
 * CatalogTabs are the sections of a screen ("Itens", "Kits"; the groups of
 * Página da loja) as a tab list: one tab is in the Tab order, and the arrow
 * keys, Home and End move between tabs, selecting the one they land on. Each
 * tab controls a panel named `panel-{id}` and is named `tab-{id}`; the view
 * renders the panels. A horizontal list moves with ArrowLeft and ArrowRight,
 * a vertical one (the settings rail of Página da loja) with ArrowUp and
 * ArrowDown, and `aria-orientation` says which, as the tabs pattern asks.
 */
import { nextTick, useTemplateRef } from 'vue'

const props = defineProps<{
  tabs: readonly { id: string; label: string }[]
  /** label is the accessible name of the list. */
  label: string
  /** orientation is how the list is laid out and which arrow keys move in it; horizontal by default. */
  orientation?: 'horizontal' | 'vertical'
}>()

/** selected is the id of the open tab. */
const selected = defineModel<string>({ required: true })

const list = useTemplateRef<HTMLElement>('list')

function targetFor(key: string, index: number): number | null {
  const count = props.tabs.length
  const [back, forward] = props.orientation === 'vertical' ? ['ArrowUp', 'ArrowDown'] : ['ArrowLeft', 'ArrowRight']
  if (key === forward) return (index + 1) % count
  if (key === back) return (index - 1 + count) % count
  if (key === 'Home') return 0
  if (key === 'End') return count - 1
  return null
}

async function onKeydown(event: KeyboardEvent, index: number): Promise<void> {
  const target = targetFor(event.key, index)
  const tab = target === null ? undefined : props.tabs[target]
  if (target === null || tab === undefined) return
  event.preventDefault()
  selected.value = tab.id
  await nextTick()
  const button = list.value?.children[target]
  if (button instanceof HTMLElement) button.focus()
}
</script>

<template>
  <div
    ref="list"
    class="tabs"
    :class="{ 'tabs--vertical': orientation === 'vertical' }"
    role="tablist"
    :aria-label="label"
    :aria-orientation="orientation === 'vertical' ? 'vertical' : 'horizontal'"
  >
    <button
      v-for="(tab, index) in tabs"
      :id="`tab-${tab.id}`"
      :key="tab.id"
      type="button"
      role="tab"
      :aria-selected="selected === tab.id"
      :aria-controls="`panel-${tab.id}`"
      :tabindex="selected === tab.id ? 0 : -1"
      @click="selected = tab.id"
      @keydown="(event) => onKeydown(event, index)"
    >
      {{ tab.label }}
    </button>
  </div>
</template>

<style scoped>
.tabs {
  display: flex;
  gap: 4px;
  border-bottom: 1px solid var(--enc-hairline);
  width: 100%;
}
.tabs [role='tab'] {
  padding: 8px 14px;
  border: 0;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  cursor: pointer;
}
.tabs [role='tab'][aria-selected='true'] {
  box-shadow: inset 0 -3px 0 var(--enc-accent);
  font-weight: 600;
}

/* Vertical: a rail of tabs, the open one a white sheet with a yellow bar on its left edge (admin v2). */
.tabs--vertical {
  flex-direction: column;
  gap: 2px;
  border-bottom: 0;
}
.tabs--vertical [role='tab'] {
  min-height: var(--enc-control-height, 32px);
  border: 1px solid transparent;
  text-align: left;
  border-radius: var(--enc-radius-card);
}
.tabs--vertical [role='tab']:hover:not([aria-selected='true']) {
  background: var(--enc-hover);
}
.tabs--vertical [role='tab'][aria-selected='true'] {
  box-shadow: inset 3px 0 0 var(--enc-accent);
  border-color: var(--enc-hairline);
  background: var(--enc-surface);
}

/*
 * Phone: tall tabs that share the row, so a thumb never misses. Tabs never
 * shrink below their words (Página da loja has five, "Informações" among
 * them): they keep slim sides and no gap so they normally all fit 390 px, and
 * the row scrolls sideways instead of letting a word spill out of its tab.
 */
@media (max-width: 640px) {
  .tabs {
    gap: 0;
    overflow-x: auto;
  }
  .tabs [role='tab'] {
    flex: 1 0 auto;
    min-height: var(--enc-control-height);
    padding-inline: 2px;
  }
  /* The row scrolls, so an outline outside a tab would be cut off. */
  .tabs [role='tab']:focus-visible {
    outline-offset: -2px;
  }
}
</style>
