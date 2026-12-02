<script setup lang="ts">
/**
 * StoreStrip is "Faixa abaixo do banner" (ADR 0037): up to four short
 * promises in a row under the banner (two columns on a phone, one below
 * 360 px; the text wraps and is never squeezed). An `info` item is plain text
 * with no hover, underline or pointer. A `link` is an underlined link and a
 * `button` a bordered button; each leads to a section of the page (it emits
 * `section` on a plain click, its href is the section's anchor) or to an
 * external `https` address, opened in a new tab with
 * `rel="noopener noreferrer nofollow"`. The address is built from the parsed
 * URL (`safeExternalUrl`); an address that does not parse leaves the item as
 * plain text. Icons are Tabler icons from a fixed list, decoration only.
 * Everything is text, never HTML.
 */
import type { SectionTarget, StorePageStrip, StoreStripItem } from '@encomendo/api'
import { computed } from 'vue'

import { sectionAnchors } from '../../appearance/targets'
import { safeExternalUrl } from '../../format'
import { plainClick } from '../homeContract'
import { stripIconComponents } from './stripIcons'

/** iconFor is the component of an icon name, or undefined for a name outside the fixed list. */
function iconFor(name: string | undefined) {
  return name !== undefined && Object.hasOwn(stripIconComponents, name) ? stripIconComponents[name as keyof typeof stripIconComponents] : undefined
}

const props = defineProps<{
  strip: StorePageStrip
  /** sectionHrefs are the hrefs of each section target, so a link opens in a new tab too. Left out, a link goes to the section's anchor. */
  sectionHrefs?: Partial<Record<SectionTarget, string>>
}>()

const emit = defineEmits<{
  /** section is a plain click on an item that leads to a section of the page. */
  section: [target: SectionTarget]
}>()

/** Entry is one item ready to draw: how, and where it leads when it is clickable. */
interface Entry {
  item: StoreStripItem
  mode: 'info' | 'section' | 'external'
  href?: string
}

const maxItems = 4

const entries = computed<Entry[]>(() =>
  props.strip.items.slice(0, maxItems).map((item): Entry => {
    if (item.kind === 'info') return { item, mode: 'info' }
    if (item.target !== undefined) return { item, mode: 'section', href: props.sectionHrefs?.[item.target] ?? `#${sectionAnchors[item.target]}` }
    const href = safeExternalUrl(item.url)
    return href === undefined ? { item, mode: 'info' } : { item, mode: 'external', href }
  }),
)

function follow(event: MouseEvent, target: SectionTarget | undefined): void {
  if (target === undefined || !plainClick(event)) return
  event.preventDefault()
  emit('section', target)
}
</script>

<template>
  <section
    v-if="entries.length > 0"
    class="strip"
    aria-label="Destaques da loja"
    data-edit-group="faixa"
  >
    <ul
      class="strip__list"
      :style="{ '--strip-count': entries.length }"
    >
      <li
        v-for="(entry, index) in entries"
        :key="index"
        class="strip__entry"
      >
        <component
          :is="entry.mode === 'info' ? 'div' : 'a'"
          class="strip__item"
          :class="[`strip__item--${entry.mode === 'info' ? 'info' : entry.item.kind}`]"
          v-bind="
            entry.mode === 'section'
              ? { href: entry.href }
              : entry.mode === 'external'
                ? { href: entry.href, target: '_blank', rel: 'noopener noreferrer nofollow' }
                : {}
          "
          @click="entry.mode === 'section' ? follow($event, entry.item.target) : undefined"
        >
          <component
            :is="iconFor(entry.item.icon)"
            v-if="iconFor(entry.item.icon)"
            class="strip__icon"
            :size="24"
            aria-hidden="true"
          />
          <span class="strip__text">{{ entry.item.text }}</span>
          <span
            v-if="entry.mode === 'external'"
            class="enc-visually-hidden"
          > (abre em nova aba)</span>
        </component>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.strip {
  box-sizing: border-box;
  padding-block: 12px;
  padding-inline: max(16px, calc((100cqi - 1200px) / 2));
  border-block: 1px solid var(--enc-hairline);
  background: var(--store-section, var(--store-surface, var(--enc-surface)));
  color: var(--enc-ink);
}
.strip__list {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 16px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.strip__entry {
  display: flex;
  min-width: 0;
}
.strip__item {
  display: flex;
  align-items: center;
  gap: 12px;
  box-sizing: border-box;
  width: 100%;
  min-height: 44px;
  color: inherit;
  font-weight: 600;
  line-height: 1.25;
}
.strip__icon {
  flex: none;
  color: var(--store-link, currentcolor);
}
.strip__text {
  min-width: 0;
  overflow-wrap: break-word;
}
.strip__item--link {
  color: var(--store-link, var(--enc-ink));
  text-decoration: underline;
  text-underline-offset: 3px;
}
.strip__item--link:hover {
  text-decoration-thickness: 2px;
}
.strip__item--button {
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
  color: var(--enc-ink);
  text-decoration: none;
}
.strip__item--button:hover {
  background: var(--enc-hover, var(--enc-surface));
}
@container store (min-width: 641px) {
  .strip__list {
    grid-template-columns: repeat(var(--strip-count), minmax(0, 1fr));
  }
}
@container store (max-width: 359px) {
  .strip__list {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
