<script setup lang="ts">
/**
 * ColourField is one colour role of "Personalizar cores": its name and hint,
 * the system colour picker and the `#RRGGBB` code as text. Typing a code only
 * changes the colour once it is a whole one (`normalizeHex`); until then the
 * field says so and the colour stays. The picker is a second way in to the
 * same value, so a person who cannot use it types the code. `problems` are
 * the contrast sentences that name this colour; they sit under the field and
 * mark it invalid.
 */
import { normalizeHex } from '@encomendo/storefront'
import { IconAlertTriangle } from '@encomendo/ui'
import { computed, ref, useId, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    label: string
    hint: string
    /** problems are the pt-BR contrast messages this role breaks, or none. */
    problems?: readonly string[]
  }>(),
  { problems: () => [] },
)

/** hex is the colour as `#RRGGBB`, upper case. */
const hex = defineModel<string>({ required: true })

const id = useId()
const text = ref(hex.value)
const wrong = ref(false)

// A change from outside (a combination picked, "Ajustar contraste") replaces what is typed.
watch(hex, (next) => {
  text.value = next
  wrong.value = false
})

const invalid = computed(() => wrong.value || props.problems.length > 0)
const describedBy = computed(() => [`${id}-hint`, wrong.value ? `${id}-error` : null, props.problems.length > 0 ? `${id}-problems` : null].filter((part) => part !== null).join(' '))

function typed(): void {
  const parsed = normalizeHex(text.value)
  wrong.value = parsed === null
  if (parsed !== null && parsed !== hex.value) hex.value = parsed
}

function picked(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  const parsed = normalizeHex(event.target.value)
  if (parsed !== null) hex.value = parsed
}
</script>

<template>
  <div class="colour">
    <label
      :for="id"
      class="colour__label"
    >{{ label }}</label>
    <p
      :id="`${id}-hint`"
      class="hint"
    >
      {{ hint }}
    </p>
    <div class="colour__inputs">
      <input
        type="color"
        class="colour__picker"
        :value="hex.toLowerCase()"
        :aria-label="`Escolher a cor de ${label}`"
        @input="picked"
      >
      <input
        :id="id"
        v-model="text"
        class="colour__code"
        type="text"
        inputmode="text"
        autocomplete="off"
        spellcheck="false"
        maxlength="7"
        :aria-invalid="invalid ? 'true' : undefined"
        :aria-describedby="describedBy"
        @input="typed"
        @blur="text = hex"
      >
    </div>
    <p
      v-if="wrong"
      :id="`${id}-error`"
      class="error"
    >
      <IconAlertTriangle
        :size="16"
        aria-hidden="true"
      />
      Confira a cor. Use o formato #RRGGBB.
    </p>
    <ul
      v-if="problems.length > 0"
      :id="`${id}-problems`"
      class="problems"
    >
      <li
        v-for="problem in problems"
        :key="problem"
      >
        <IconAlertTriangle
          :size="16"
          aria-hidden="true"
        />
        {{ problem }}
      </li>
    </ul>
  </div>
</template>

<style scoped>
.colour {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  min-width: 0;
}
.colour__label {
  font-weight: 600;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  display: flex;
  align-items: center;
  gap: var(--enc-space-1);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.problems {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  margin: 0;
  padding: 0;
  list-style: none;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.problems li {
  display: flex;
  align-items: flex-start;
  gap: var(--enc-space-1);
}
.problems svg {
  flex: none;
  margin-top: 2px;
}
.colour__inputs {
  display: flex;
  align-items: center;
  gap: var(--enc-space-2);
}
.colour__picker {
  flex: none;
  width: 48px;
  height: var(--enc-control-height, 32px);
  padding: 2px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  cursor: pointer;
}
.colour__code {
  width: 9ch;
  min-width: 0;
  height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-family: var(--enc-font-mono, monospace);
  text-transform: uppercase;
}
.colour__code[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}

@media (max-width: 640px) {
  .colour__picker {
    width: var(--enc-control-height);
  }
  .colour__code {
    flex: 1;
  }
}
</style>
