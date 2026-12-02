<script setup lang="ts">
/**
 * CategoryRail is Clássica's catalog list (ADR 0036): "Catálogo de {peças}"
 * over the store's categories that have an item on the page, with "Kits
 * prontos" under them when both sections are on. A category is a button that
 * emits `choose`; "Kits prontos" and "Monte o seu" are real links that emit
 * `navigate` on a plain click. It is one list in two shapes: with
 * `collapsible` it is a native `<details>` whose 48 px `<summary>` carries the
 * title (a phone, or a page too narrow for a column), and choosing a category
 * closes it; otherwise it is a titled column that is always open. The parent
 * draws both and a container query shows one, so the shape follows the page
 * and not the window.
 */
import { IconChevronDown, IconChevronRight } from '@tabler/icons-vue'
import { computed, ref, useId } from 'vue'

import { plainClick } from '../homeContract'

interface RailLink {
  href: string
  /** current marks the view the page is on. */
  current?: boolean
}

const props = defineProps<{
  /** title is the pt-BR heading, "Catálogo de {peças}". */
  title: string
  categories: { id: string; name: string }[]
  /** selected is the catalog's chosen category, shown pressed. */
  selected: string | null
  /** kits is the "Kits prontos" entry; left out when that view is not offered beside the catalog. */
  kits?: RailLink
  /** build is the "Monte o seu" entry, offered where the categories are not (the kits view). */
  build?: RailLink
  collapsible: boolean
}>()

const emit = defineEmits<{
  choose: [categoryId: string]
  navigate: [target: 'kits' | 'build']
}>()

const titleId = useId()
const open = ref(false)
const shape = computed(() => (props.collapsible ? 'details' : 'div'))

function choose(categoryId: string): void {
  open.value = false
  emit('choose', categoryId)
}

function follow(event: MouseEvent, target: 'kits' | 'build'): void {
  if (!plainClick(event)) return
  event.preventDefault()
  open.value = false
  emit('navigate', target)
}
</script>

<template>
  <nav
    class="rail"
    :class="{ 'rail--collapsible': collapsible }"
    :aria-labelledby="titleId"
  >
    <component
      :is="shape"
      class="rail__box"
      :open="collapsible ? open : undefined"
      @toggle="collapsible && (open = ($event.target as HTMLDetailsElement).open)"
    >
      <summary
        v-if="collapsible"
        :id="titleId"
        class="rail__summary"
      >
        <span class="rail__title">{{ title }}</span>
        <IconChevronDown
          class="rail__caret"
          :size="22"
          aria-hidden="true"
        />
      </summary>
      <h2
        v-else
        :id="titleId"
        class="rail__title rail__title--heading"
      >
        {{ title }}
      </h2>
      <ul class="rail__list">
        <li
          v-for="category in categories"
          :key="category.id"
        >
          <button
            type="button"
            class="rail__entry"
            :aria-pressed="selected === category.id"
            @click="choose(category.id)"
          >
            {{ category.name }}
            <IconChevronRight
              :size="18"
              aria-hidden="true"
            />
          </button>
        </li>
        <li v-if="kits">
          <a
            class="rail__entry"
            :href="kits.href"
            :aria-current="kits.current ? 'page' : undefined"
            @click="follow($event, 'kits')"
          >
            Kits prontos
            <IconChevronRight
              :size="18"
              aria-hidden="true"
            />
          </a>
        </li>
        <li v-if="build">
          <a
            class="rail__entry"
            :href="build.href"
            @click="follow($event, 'build')"
          >
            Monte o seu
            <IconChevronRight
              :size="18"
              aria-hidden="true"
            />
          </a>
        </li>
      </ul>
    </component>
  </nav>
</template>

<style scoped>
.rail__title {
  font-family: var(--store-display-font, inherit);
  font-weight: 700;
  line-height: 1.2;
}
.rail__title--heading {
  margin: 0 0 12px;
  padding-bottom: 12px;
  border-bottom: 2px solid var(--enc-ink);
  font-size: 24px;
}
.rail__summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  box-sizing: border-box;
  min-height: 48px;
  padding: 0 16px;
  list-style: none;
  cursor: pointer;
}
.rail__summary::-webkit-details-marker {
  display: none;
}
.rail__summary .rail__title {
  font-size: 18px;
}
.rail__caret {
  flex: none;
  transition: transform 0.15s;
}
.rail__box[open] .rail__caret {
  transform: rotate(180deg);
}
.rail__list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.rail__entry {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  box-sizing: border-box;
  width: 100%;
  min-height: 48px;
  padding: 0 4px;
  border: 0;
  border-bottom: 1px solid var(--enc-hairline);
  background: none;
  color: var(--enc-ink);
  font: inherit;
  font-size: 17px;
  text-align: left;
  text-decoration: none;
  cursor: pointer;
}
.rail__entry:hover {
  background: var(--enc-hover);
}
/* The chosen category is told by weight and the owner's colour as a rule, never by colour alone. */
.rail__entry[aria-pressed='true'],
.rail__entry[aria-current='page'] {
  border-left: 4px solid var(--enc-brand, var(--enc-ink));
  padding-left: 8px;
  font-weight: 700;
}
/* Open as a disclosure the list is a panel under the bar. */
.rail--collapsible .rail__list {
  padding: 0 16px 8px;
  border-top: 1px solid var(--enc-hairline);
}
@container store (min-width: 641px) {
  .rail--collapsible .rail__list {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 32px;
  }
}
</style>
