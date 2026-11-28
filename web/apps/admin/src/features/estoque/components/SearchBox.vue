<script setup lang="ts">
/**
 * SearchBox is the "Buscar item" field of Itens and Contagem. With a `delay`
 * it waits a moment after the last key before it says `search`; Enter says it
 * at once. Without one it says it on every key, for a list filtered in place.
 */
import { onBeforeUnmount, ref, useId, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    modelValue: string
    /** delay is the wait in milliseconds after the last key; 0 says `search` on every key. */
    delay?: number
  }>(),
  { delay: 0 },
)

const emit = defineEmits<{
  'update:modelValue': [text: string]
  search: [text: string]
}>()

const id = useId()
const text = ref(props.modelValue)
let timer: ReturnType<typeof setTimeout> | undefined

// A reset from outside, such as the Contagem clearing its search, shows in the field.
watch(
  () => props.modelValue,
  (value) => (text.value = value),
)

function typed(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  text.value = event.target.value
  emit('update:modelValue', text.value)
  clearTimeout(timer)
  if (props.delay === 0) emit('search', text.value)
  else timer = setTimeout(() => emit('search', text.value), props.delay)
}

function searchNow(): void {
  clearTimeout(timer)
  emit('search', text.value)
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <form
    class="search"
    role="search"
    @submit.prevent="searchNow"
  >
    <label :for="id">Buscar item</label>
    <input
      :id="id"
      type="search"
      autocomplete="off"
      :value="text"
      @input="typed"
    >
  </form>
</template>

<style scoped>
.search {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
label {
  font-weight: 600;
}
input {
  height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
</style>
