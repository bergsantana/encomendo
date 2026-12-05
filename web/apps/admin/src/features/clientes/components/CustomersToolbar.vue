<script setup lang="ts">
/**
 * CustomersToolbar is the search above the customer list: one box, full width
 * on the phone. Typing waits a moment before asking for a new page; Enter asks
 * at once. "Novo cliente" is the screen's action, in its header (admin v2).
 */
import { PageToolbar } from '@encomendo/ui'
import { onBeforeUnmount, useId, useTemplateRef } from 'vue'

const query = defineModel<string>({ required: true })

const emit = defineEmits<{
  /** search asks the parent to read the first page with the text in the box. */
  search: []
}>()

const input = useTemplateRef<HTMLInputElement>('input')

const searchId = useId()
let timer: ReturnType<typeof setTimeout> | undefined

function typed(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  query.value = event.target.value
  clearTimeout(timer)
  timer = setTimeout(() => emit('search'), 300)
}

function searchNow(): void {
  clearTimeout(timer)
  emit('search')
}

onBeforeUnmount(() => clearTimeout(timer))

defineExpose({
  /** focus puts the cursor in the search box, for "Limpar a busca" to hand it back. */
  focus: (): void => input.value?.focus(),
})
</script>

<template>
  <PageToolbar label="Filtros dos clientes">
    <form
      class="search"
      role="search"
      @submit.prevent="searchNow"
    >
      <label :for="searchId">Buscar por nome ou WhatsApp</label>
      <input
        :id="searchId"
        ref="input"
        type="search"
        placeholder="Nome ou WhatsApp"
        autocomplete="off"
        :value="query"
        @input="typed"
      >
    </form>
  </PageToolbar>
</template>

<style scoped>
.search {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: min(360px, 100%);
}
.search label {
  font-weight: 600;
}
.search input {
  height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
.search input::placeholder {
  color: var(--enc-ink-secondary);
}

/* Phone: the search takes the whole width. */
@media (max-width: 640px) {
  .search {
    width: 100%;
  }
}
</style>
