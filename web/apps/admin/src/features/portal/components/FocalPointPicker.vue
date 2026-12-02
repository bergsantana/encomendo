<script setup lang="ts">
/**
 * FocalPointPicker is "Enquadramento da foto de capa": the cover photo as one
 * focusable control. A tap or click marks the main point; the arrow keys move
 * it by 1 % (Shift: 10 %); "Centralizar" puts it back. The point is in whole
 * percent of each axis, clamped to 0 to 100, and the marker is a ring with a
 * crosshair so it never depends on colour. The preview follows the model at
 * once; the point is saved with the tab's "Salvar".
 */
import type { CoverFocalPoint } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, useId, useTemplateRef } from 'vue'

withDefaults(
  defineProps<{
    /** src is the saved photo. */
    src: string
    /** error is the server's refusal of the point ("Escolha um ponto da foto de capa."). */
    error?: string | null
    /** legend names the photo's framing; the footer photo has its own. */
    legend?: string
  }>(),
  { error: null, legend: 'Enquadramento da foto de capa' },
)

/** focal is the point drafted; null is the centre, which the request leaves out (the server centres the photo). */
const focal = defineModel<CoverFocalPoint | null>({ required: true })

const prefix = useId()
const image = useTemplateRef<HTMLImageElement>('image')

const centre: CoverFocalPoint = { x: 50, y: 50 }
const point = computed(() => focal.value ?? centre)
const name = computed(() => `Ponto principal: ${point.value.x}% na horizontal, ${point.value.y}% na vertical`)

const clamp = (value: number): number => Math.min(100, Math.max(0, Math.round(value)))

/**
 * mark places the point where the pointer touched the photo. A click with no
 * detail is the keyboard pressing the button (Enter or Space), which has no
 * position, so it changes nothing; the arrows are the keyboard's way.
 */
function mark(event: MouseEvent): void {
  const box = image.value?.getBoundingClientRect()
  if (event.detail === 0 || box === undefined || box.width === 0 || box.height === 0) return
  focal.value = {
    x: clamp(((event.clientX - box.left) / box.width) * 100),
    y: clamp(((event.clientY - box.top) / box.height) * 100),
  }
}

const moves: Record<string, [number, number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
}

function nudge(event: KeyboardEvent): void {
  const move = moves[event.key]
  if (move === undefined) return
  event.preventDefault()
  const step = event.shiftKey ? 10 : 1
  focal.value = { x: clamp(point.value.x + move[0] * step), y: clamp(point.value.y + move[1] * step) }
}
</script>

<template>
  <fieldset class="framing">
    <legend>{{ legend }}</legend>
    <button
      type="button"
      class="photo"
      :aria-label="name"
      aria-keyshortcuts="ArrowLeft ArrowRight ArrowUp ArrowDown"
      :aria-describedby="`${prefix}-hint ${prefix}-keys`"
      @click="mark"
      @keydown="nudge"
    >
      <img
        ref="image"
        :src="src"
        alt=""
        class="photo__image"
      >
      <span
        class="marker"
        aria-hidden="true"
        :style="{ left: `${point.x}%`, top: `${point.y}%` }"
      />
    </button>
    <p
      :id="`${prefix}-hint`"
      class="hint"
    >
      Toque na foto para escolher o ponto principal.
    </p>
    <!-- The arrows have no visible hint: a touch or mouse owner does not need one, a screen reader owner does. -->
    <p
      :id="`${prefix}-keys`"
      class="enc-visually-hidden"
    >
      Use as setas para mover o ponto; com Shift, de 10 em 10.
    </p>
    <!-- A name that changes under a focused button is not always read; this says it. -->
    <p
      role="status"
      class="enc-visually-hidden"
    >
      {{ name }}
    </p>
    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>
    <div>
      <BaseButton @click="focal = null">
        Centralizar
      </BaseButton>
    </div>
  </fieldset>
</template>

<style scoped>
.framing {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.photo {
  position: relative;
  display: block;
  width: 100%;
  max-width: 480px;
  padding: 0;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  line-height: 0;
  cursor: crosshair;
  touch-action: manipulation;
}
.photo:focus-visible {
  outline: 2px solid var(--enc-accent);
  outline-offset: 2px;
}
.photo__image {
  display: block;
  width: 100%;
  height: auto;
  border-radius: calc(var(--enc-radius-card) - 1px);
  pointer-events: none;
}
/* A white ring inside a graphite one with a crosshair: readable over any photo, and not a colour alone. */
.marker {
  position: absolute;
  width: 28px;
  height: 28px;
  transform: translate(-50%, -50%);
  border: 2px solid #fff;
  border-radius: 50%;
  box-shadow:
    0 0 0 2px var(--enc-ink),
    inset 0 0 0 2px var(--enc-ink);
  pointer-events: none;
}
.marker::before,
.marker::after {
  content: '';
  position: absolute;
  background: #fff;
  box-shadow: 0 0 0 1px var(--enc-ink);
}
.marker::before {
  top: 50%;
  left: 4px;
  right: 4px;
  height: 2px;
  transform: translateY(-50%);
}
.marker::after {
  left: 50%;
  top: 4px;
  bottom: 4px;
  width: 2px;
  transform: translateX(-50%);
}

@media (max-width: 640px) {
  .framing :deep(.enc-button) {
    width: 100%;
  }
}
</style>
