<script setup lang="ts">
/**
 * BaseButton is the only button. Use variant "primary" once per screen
 * (graphite); everything else is "secondary", and "quiet" is for the
 * low-weight actions that sit beside a primary or secondary one ("Cancelar",
 * "Ver todos", a row's own action). Hover and pressed states are a shade of
 * grey, never a colour: colour only means status.
 */
withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'quiet'
    type?: 'button' | 'submit'
    disabled?: boolean
  }>(),
  { variant: 'secondary', type: 'button', disabled: false },
)

defineEmits<{ click: [event: MouseEvent] }>()
</script>

<template>
  <button
    class="enc-button"
    :class="`enc-button--${variant}`"
    :type="type"
    :disabled="disabled"
    @click="$emit('click', $event)"
  >
    <slot />
  </button>
</template>

<style scoped>
.enc-button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--enc-space-2, 8px);
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border-radius: var(--enc-radius-card);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
  transition: background-color var(--enc-duration, 120ms) var(--enc-ease, ease-out);
}
.enc-button:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}
.enc-button--primary {
  background: var(--enc-primary);
  color: var(--enc-primary-text);
  border: 1px solid var(--enc-primary);
}
.enc-button--primary:hover:not(:disabled),
.enc-button--primary:active:not(:disabled) {
  background: var(--enc-primary-hover);
}
.enc-button--secondary {
  background: var(--enc-surface);
  color: var(--enc-ink);
  border: 1px solid var(--enc-secondary-border);
}
.enc-button--quiet {
  background: transparent;
  color: var(--enc-ink);
  border: 1px solid transparent;
}
.enc-button--secondary:hover:not(:disabled),
.enc-button--quiet:hover:not(:disabled) {
  background: var(--enc-hover);
}
.enc-button--secondary:active:not(:disabled),
.enc-button--quiet:active:not(:disabled) {
  background: var(--enc-pressed);
}
</style>
