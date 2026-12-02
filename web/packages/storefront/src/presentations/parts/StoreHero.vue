<script setup lang="ts">
/**
 * StoreHero is the "Capa" of a styled store page (ADR 0036): the owner's
 * cover photo framed on the saved point, the title (the store's name when
 * empty), the text (the store's description when empty) and at most one
 * button with a fixed label. Everything is text interpolation, never HTML.
 * The photo URL goes through `safeUrl`; with no usable photo the hero is a
 * flat block of the owner's colour with white text, never a stock image.
 *
 * "Ver kits prontos" and "Monte o seu" are real links that emit `navigate`
 * on a plain click; the fit question emits `fit`, and the page moves focus to
 * its fit control. Render it only when `page.hero` is set. A style may put
 * its fit control in the `aside` slot (Esportiva's select): a solid band under
 * the panel on a phone, a card on the right of the photo from 641 px; the fit
 * button is then left out.
 */
import type { StorePage } from '@encomendo/api'
import { IconArrowRight } from '@tabler/icons-vue'
import { computed, useId, useSlots } from 'vue'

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

function follow(event: MouseEvent, target: 'kits' | 'build'): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('navigate', target)
}
</script>

<template>
  <section
    class="hero"
    :class="[cover ? 'hero--photo' : 'hero--flat', { 'hero--aside': $slots.aside }]"
    :aria-labelledby="titleId"
  >
    <img
      v-if="cover"
      class="hero__photo"
      :src="cover"
      alt=""
      :style="position"
    >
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
        :href="links[action.target]"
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
  color: #fff;
}
.hero--photo {
  display: flex;
  min-height: 240px;
  background: #1b1d20;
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
  background: #fff;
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
  background: var(--enc-brand, var(--enc-primary));
  color: #fff;
  font: inherit;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}
/* On the owner's colour the button turns white, so it never vanishes into its own ground. */
.hero--flat .hero__action {
  background: #fff;
  color: var(--enc-ink);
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
  background: #1b1d20;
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
