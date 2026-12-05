<script setup lang="ts">
/**
 * BaseInput is the labelled text field. Its error and its hint sit right
 * under it, linked by aria-describedby, so screen readers read them with the
 * field; the error has an icon, so it never relies on color alone.
 */
import { IconAlertCircle, IconEye, IconEyeOff } from '@tabler/icons-vue'
import { computed, ref, useId, useTemplateRef } from 'vue'

const props = withDefaults(
  defineProps<{
    /** pt-BR label, always visible. */
    label: string
    type?: 'text' | 'email' | 'password' | 'date'
    /** Browser autofill hint, e.g. "username" or "current-password". */
    autocomplete?: string
    /** pt-BR message for a field the user must fix; marks the field invalid. */
    error?: string | null
    /** pt-BR help that stays under the field, such as a password rule. */
    hint?: string | null
    required?: boolean
  }>(),
  { type: 'text', autocomplete: 'off', error: null, hint: null, required: false },
)

// Attributes such as inputmode, and class and style too, go to the input,
// not the wrapper. They are bound first, so the field's own id and links win.
defineOptions({ inheritAttrs: false })

const model = defineModel<string>({ required: true })

const id = useId()
const errorId = `${id}-error`
const hintId = `${id}-hint`
const invalid = computed(() => props.error !== null && props.error !== '')
const hasHint = computed(() => props.hint !== null && props.hint !== '')
const describedBy = computed(() => [invalid.value ? errorId : null, hasHint.value ? hintId : null].filter((part) => part !== null).join(' ') || undefined)
const input = useTemplateRef<HTMLInputElement>('input')

const isPassword = computed(() => props.type === 'password')
const revealed = ref(false)
const inputType = computed(() => (isPassword.value && revealed.value ? 'text' : props.type))

defineExpose({
  /** focus moves the keyboard to the field, e.g. to the first one a failed submit asks to fix. */
  focus: (): void => input.value?.focus(),
})
</script>

<template>
  <div class="enc-field">
    <label
      :for="id"
      class="enc-field__label"
    >{{ label }}</label>
    <div class="enc-field__control">
      <input
        v-bind="$attrs"
        :id="id"
        ref="input"
        v-model="model"
        class="enc-field__input"
        :class="{ 'enc-field__input--revealable': isPassword }"
        :type="inputType"
        :autocomplete="autocomplete"
        :required="required"
        :aria-required="required ? 'true' : undefined"
        :aria-invalid="invalid ? 'true' : undefined"
        :aria-describedby="describedBy"
        :autocapitalize="isPassword ? 'off' : undefined"
        :autocorrect="isPassword ? 'off' : undefined"
        :spellcheck="isPassword ? 'false' : undefined"
      >
      <!-- The label alone says the state; aria-pressed as well would read "Ocultar senha, pressed". -->
      <button
        v-if="isPassword"
        type="button"
        class="enc-field__reveal"
        :aria-label="revealed ? 'Ocultar senha' : 'Mostrar senha'"
        :aria-controls="id"
        @click="revealed = !revealed"
      >
        <component
          :is="revealed ? IconEyeOff : IconEye"
          :size="20"
          aria-hidden="true"
        />
      </button>
    </div>
    <p
      v-if="invalid"
      :id="errorId"
      class="enc-field__error"
    >
      <IconAlertCircle
        :size="16"
        aria-hidden="true"
      />
      {{ error }}
    </p>
    <p
      v-if="hasHint"
      :id="hintId"
      class="enc-field__hint"
    >
      {{ hint }}
    </p>
  </div>
</template>

<style scoped>
.enc-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.enc-field__label {
  font-weight: 600;
}
.enc-field__control {
  position: relative;
  display: flex;
}
.enc-field__input {
  flex: 1;
  min-width: 0;
  height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
.enc-field__input--revealable {
  /* Room for the button, so a long password never runs under it. */
  padding-right: var(--enc-control-height, 32px);
}
/* Edge draws its own eye in a password field; one button is enough. */
.enc-field__input--revealable::-ms-reveal {
  display: none;
}
.enc-field__reveal {
  position: absolute;
  inset: 0 0 0 auto;
  display: grid;
  place-items: center;
  width: var(--enc-control-height, 32px);
  padding: 0;
  border: 0;
  border-radius: 0 var(--enc-radius-card) var(--enc-radius-card) 0;
  background: none;
  color: var(--enc-ink-secondary);
  cursor: pointer;
}
.enc-field__reveal:hover {
  background: var(--enc-hover);
  color: var(--enc-ink);
}
.enc-field__reveal:focus-visible {
  /* Inside the field: the global ring's offset would sit on its border. */
  outline-offset: -2px;
}
.enc-field__input[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}
.enc-field__error {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 0;
  color: var(--enc-status-alert-text);
}
.enc-field__hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
</style>
