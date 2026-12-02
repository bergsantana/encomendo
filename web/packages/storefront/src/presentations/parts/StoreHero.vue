<script setup lang="ts">
/**
 * StoreHero is the "Capa" of a styled store page (ADR 0036): the owner's
 * cover photo framed on the saved point, the title (the store's name when
 * empty), the text (the store's description when empty) and at most one
 * button with a fixed label. Everything is text interpolation, never HTML.
 * The photo URL goes through `safeUrl`; with no usable photo the hero is a
 * flat block of the owner's colour with white text, never a stock image.
 *
 * The button's words are the owner's `label`, or the target's default words.
 * "Ver kits prontos" and "Monte o seu" are real links that emit `navigate`
 * on a plain click; "Acompanhar pedido", "Sobre a loja" and the footer emit
 * `section` (their href is the anchor on the page); the fit question emits
 * `fit`, and the page moves focus to its fit control. `shade` lays that
 * percent of black over the photo, under the style's own text scrim, and
 * `panel` puts the text on a solid area of the page's section colour (ADR 0037). Render it only when `page.hero` is set. A style may put
 * its fit control in the `aside` slot (Esportiva's select): a solid band under
 * the panel on a phone, a card on the right of the photo from 641 px; the fit
 * button is then left out.
 */
import type { SectionTarget, StorePage } from '@encomendo/api'
import { IconArrowRight } from '@tabler/icons-vue'
import { computed, useId, useSlots } from 'vue'

import { sectionAnchors } from '../../appearance/targets'
import { safeUrl } from '../../format'
import { plainClick, type HomeLinks } from '../homeContract'
import { focalPosition, heroAction } from './hero'

const props = defineProps<{
  page: StorePage
  links: HomeLinks
}>()

const emit = defineEmits<{
  /** navigate is a plain click on "Ver kits prontos" or "Monte o seu". */
  navigate: [target: 'kits' | 'build']
  /** section is a plain click on a button to "Acompanhar pedido", "Sobre a loja" or the footer. */
  section: [target: SectionTarget]
  /** fit is a click on the fit question: the page focuses its fit control. */
  fit: []
}>()

const titleId = useId()
const cover = computed(() => safeUrl(props.page.cover?.url))
const position = computed(() => ({ objectPosition: focalPosition(props.page.hero?.focalPoint) }))
const title = computed(() => props.page.hero?.title || props.page.name)
const text = computed(() => props.page.hero?.text || props.page.info?.description)
const slots = useSlots()
/**
 * action is the hero's button. A style that holds its fit control in the `aside`
 * slot (Esportiva's select) draws no fit button: the control is the question,
 * and a button with the same name would be a second copy of it.
 */
const action = computed(() => {
  const found = heroAction(props.page)
  return found?.target === 'fit' && slots.aside !== undefined ? undefined : found
})

/** shade is the owner's black over the photo, 0 to 80 %; undefined keeps the style's own scrim. */
const shade = computed(() => {
  const value = props.page.hero?.shade
  return value === undefined || !Number.isFinite(value) ? undefined : Math.min(80, Math.max(0, value)) / 100
})
const panel = computed(() => props.page.hero?.panel === true)

/** hrefFor is the button's address: the route of kits and Monte o seu, the anchor of the other sections. */
function hrefFor(target: Exclude<NonNullable<typeof action.value>['target'], 'fit'>): string {
  return target === 'kits' || target === 'build' ? props.links[target] : `#${sectionAnchors[target]}`
}

function follow(event: MouseEvent, target: Exclude<NonNullable<typeof action.value>['target'], 'fit'>): void {
  if (!plainClick(event)) return
  event.preventDefault()
  if (target === 'kits' || target === 'build') emit('navigate', target)
  else emit('section', target)
}
</script>

<template>
  <section
    class="hero"
    :class="[cover ? 'hero--photo' : 'hero--flat', { 'hero--aside': $slots.aside, 'hero--shaded': cover && shade !== undefined, 'hero--panel': panel }]"
    :aria-labelledby="titleId"
    data-edit-group="banner"
  >
    <img
      v-if="cover"
      class="hero__photo"
      :src="cover"
      alt=""
      :style="position"
    >
    <div
      v-if="cover && shade !== undefined"
      class="hero__shade"
      :style="{ opacity: shade }"
      aria-hidden="true"
    />
    <div class="hero__panel">
      <h2
        :id="titleId"
        class="hero__title"
      >
        {{ title }}
      </h2>
      <p
        v-if="text"
        class="hero__text"
      >
        {{ text }}
      </p>
      <button
        v-if="action?.target === 'fit'"
        type="button"
        class="hero__action"
        @click="emit('fit')"
      >
        {{ action.label }}
      </button>
      <a
        v-else-if="action"
        class="hero__action"
        :href="hrefFor(action.target)"
        @click="follow($event, action.target)"
      >
        {{ action.label }}
        <IconArrowRight
          :size="20"
          aria-hidden="true"
        />
      </a>
    </div>
    <div
      v-if="$slots.aside"
      class="hero__aside"
    >
      <slot name="aside" />
    </div>
  </section>
</template>

<style scoped>
/*
 * The text never sits on the bare photo: an owner's photo can be light
 * anywhere, so the title and text sit on a flat graphite scrim (the whole
 * photo on a phone, a left panel from 641 px) and keep 4.5:1 whatever the
 * picture: white on graphite at 72 % over pure white is still above 6:1.
 */
.hero {
  --hero-content-edge: max(16px, calc((100cqi - 1200px) / 2));
  position: relative;
  overflow: hidden;
  color: var(--store-white, #fff);
}
.hero--photo {
  display: flex;
  min-height: 240px;
  background: var(--store-graphite, #1b1d20);
}
.hero--flat {
  background: var(--enc-brand, var(--enc-primary));
}
.hero__photo {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.hero__panel {
  position: relative;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: flex-start;
  gap: 10px;
  width: 100%;
  padding: 24px 16px;
}
.hero--photo .hero__panel {
  background: rgb(27 29 32 / 72%);
}
.hero__panel > * {
  margin: 0;
}
.hero__title {
  max-width: 18ch;
  font-size: 30px;
  line-height: 1.02;
  overflow-wrap: anywhere;
}
.hero__title::after {
  content: '';
  display: block;
  width: 56px;
  height: 4px;
  margin-top: 10px;
  background: var(--enc-brand, currentcolor);
}
.hero--flat .hero__title::after {
  background: var(--store-white, #fff);
}
.hero__text {
  max-width: 46ch;
  font-size: 16px;
  line-height: 1.45;
  overflow-wrap: anywhere;
}
.hero__action {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: var(--enc-control-height, 48px);
  margin-top: 4px;
  padding: 0 20px;
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-primary);
  color: var(--enc-primary-text, var(--store-white, #fff));
  font: inherit;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}
/* On the owner's colour the button turns white, so it never vanishes into its own ground. */
.hero--flat .hero__action {
  background: var(--store-white, #fff);
  color: var(--enc-ink);
}
/*
 * The owner's shade only darkens the photo further: the style's graphite scrim
 * stays behind the text, so a light photo under 40 % black never leaves white
 * text on a bare picture (below 3:1).
 */
.hero__shade {
  position: absolute;
  inset: 0;
  background: var(--store-black, #000);
}
/* A solid area behind the text: the page's section colour, with the page's ink. */
.hero--panel .hero__panel {
  width: auto;
  max-width: calc(100% - 32px);
  margin: 16px;
  background: var(--store-section, var(--enc-surface));
  color: var(--enc-ink);
  border-radius: var(--enc-radius-card);
}
.hero--panel.hero--photo .hero__panel {
  background: var(--store-section, var(--enc-surface));
}
.hero--panel.hero--photo:not(.hero--aside) {
  align-items: center;
}
.hero--panel .hero__title::after {
  background: var(--enc-brand, currentcolor);
}
/* With a theme the flat hero is the header's colour pair, which the theme keeps at 4.5:1. */
[data-themed] .hero--flat {
  background: var(--store-header-bg);
  color: var(--store-header-ink);
}
[data-themed] .hero--flat .hero__title::after {
  background: currentcolor;
}
[data-themed] .hero--flat .hero__action {
  background: var(--enc-primary);
  color: var(--enc-primary-text);
}
/* The aside is opaque graphite, so what it holds reads on any photo. */
.hero--aside {
  display: flex;
  flex-direction: column;
}
.hero__aside {
  position: relative;
  box-sizing: border-box;
  padding: 16px;
  background: var(--store-graphite, #1b1d20);
}
@container store (min-width: 641px) {
  .hero--photo {
    min-height: 360px;
  }
  .hero--aside {
    flex-direction: row;
    align-items: center;
  }
  .hero--aside .hero__panel {
    flex: 0 1 auto;
    min-width: 0;
  }
  .hero.hero--panel .hero__panel {
    width: min(560px, calc(100% - var(--hero-content-edge) - 16px));
    margin: 24px 16px 24px var(--hero-content-edge);
    padding: 32px;
  }
  .hero__aside {
    flex: none;
    width: 360px;
    margin: 24px max(16px, calc((100cqi - 1200px) / 2)) 24px auto;
    border-radius: var(--enc-radius-card);
    background: rgb(27 29 32 / 92%);
  }
  .hero__panel {
    gap: 16px;
    padding: 40px 32px 40px var(--hero-content-edge);
  }
  .hero--photo .hero__panel {
    width: min(100%, calc(var(--hero-content-edge) + 560px));
    background: rgb(27 29 32 / 86%);
  }
  .hero__title {
    font-size: 48px;
  }
  .hero__text {
    font-size: 17px;
  }
}
@container store (min-width: 1100px) {
  .hero--photo {
    min-height: 420px;
  }
  .hero__title {
    font-size: 60px;
  }
}
</style>
