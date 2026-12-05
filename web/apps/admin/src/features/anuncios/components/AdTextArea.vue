<script setup lang="ts">
/**
 * AdTextArea is a labelled multi-line field for the ad's texts: a hint, an
 * error with an icon (never color alone), and a count "{n}/{limit}" so the
 * store sees the limit before the server refuses it. The error and the hint are
 * linked by aria-describedby.
 */
import { IconAlertCircle } from '@encomendo/ui'
import { computed, nextTick, useId, useTemplateRef } from 'vue'

const props = withDefaults(
  defineProps<{
    label: string
    limit: number
    rows?: number
    hint?: string | null
    error?: string | null
  }>(),
  { rows: 4, hint: null, error: null },
)

const model = defineModel<string>({ required: true })

const id = useId()
const area = useTemplateRef<HTMLTextAreaElement>('area')
const invalid = computed(() => props.error !== null && props.error !== '')
const describedBy = computed(() => [invalid.value ? `${id}-error` : null, props.hint ? `${id}-hint` : null, `${id}-count`].filter((part) => part !== null).join(' '))

/**
 * insertAtCaret puts `text` where the caret is (or replaces the selection),
 * keeps the field's value in step and leaves the caret after it, so a button
 * such as "Inserir primeiro nome" works like typing.
 */
async function insertAtCaret(text: string): Promise<void> {
  const element = area.value
  const start = element?.selectionStart ?? model.value.length
  const end = element?.selectionEnd ?? model.value.length
  model.value = `${model.value.slice(0, start)}${text}${model.value.slice(end)}`
  await nextTick()
  element?.focus()
  element?.setSelectionRange(start + text.length, start + text.length)
}

defineExpose({ insertAtCaret })
</script>

<template>
  <div class="field">
    <label
      :for="id"
      class="label"
    >{{ label }}</label>
    <textarea
      :id="id"
      ref="area"
      v-model="model"
      :rows="rows"
      :aria-invalid="invalid ? 'true' : undefined"
      :aria-describedby="describedBy"
    />
    <p
      v-if="invalid"
      :id="`${id}-error`"
      class="error"
    >
      <IconAlertCircle
        :size="16"
        aria-hidden="true"
      />
      {{ error }}
    </p>
    <p
      v-if="hint"
      :id="`${id}-hint`"
      class="hint"
    >
      {{ hint }}
    </p>
    <p
      :id="`${id}-count`"
      class="hint enc-number"
    >
      {{ model.length }}/{{ limit }}
    </p>
  </div>
</template>

<style scoped>
.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 100%;
}
.label {
  font-weight: 600;
}
textarea {
  padding: 6px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  resize: vertical;
}
textarea[aria-invalid='true'] {
  border-color: var(--enc-status-alert-text);
}
p {
  margin: 0;
}
.error {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--enc-status-alert-text);
}
.hint {
  color: var(--enc-ink-secondary);
}
</style>
