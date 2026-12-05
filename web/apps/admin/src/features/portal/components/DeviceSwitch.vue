<script setup lang="ts">
/**
 * DeviceSwitch is the segmented control of the preview panel: "Computador" or
 * "Celular", the one pressed marked by its fill, weight and a yellow bar (not
 * a colour of its own). It only exists where a desktop page fits beside the
 * form (1360 px and up); the view draws it only then, so a narrower window
 * never offers a frame it cannot show (ADR 0036).
 */
/** Device is the preview's frame: a 390 px phone or a 1280 px desktop page. */
export type Device = 'phone' | 'desktop'

const device = defineModel<Device>({ required: true })

const devices: readonly { id: Device; label: string }[] = [
  { id: 'desktop', label: 'Computador' },
  { id: 'phone', label: 'Celular' },
]
</script>

<template>
  <div
    class="segmented"
    role="group"
    aria-label="Tamanho da prévia"
  >
    <button
      v-for="option in devices"
      :key="option.id"
      type="button"
      class="segment"
      :class="{ 'segment--on': device === option.id }"
      :aria-pressed="device === option.id"
      @click="device = option.id"
    >
      {{ option.label }}
    </button>
  </div>
</template>

<style scoped>
.segmented {
  display: inline-flex;
  padding: 2px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.segment {
  height: calc(var(--enc-control-height, 32px) - 6px);
  padding: 0 12px;
  border: 0;
  border-radius: 5px;
  background: none;
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.segment:hover:not(.segment--on) {
  background: var(--enc-hover);
}
/* Selection is an inset line, as on the tabs: the bar under the word says which one is on. */
.segment--on {
  background: var(--enc-ground);
  box-shadow: inset 0 -3px 0 var(--enc-accent);
}
</style>
