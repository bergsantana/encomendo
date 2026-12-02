<script setup lang="ts">
/**
 * OrdersToolbar is the row above the order list: the search box ("Buscar por
 * número ou cliente"), "Só com alerta", "Da loja" (orders made on the store page) and "Novo pedido" (only for roles that
 * write orders). Typing waits a moment before asking for a new page; Enter
 * asks at once.
 */
import { BaseButton, PageToolbar } from '@encomendo/ui'
import { onBeforeUnmount, useId } from 'vue'

defineProps<{
  canWrite: boolean
}>()

const query = defineModel<string>('query', { required: true })
const alertOnly = defineModel<boolean>('alertOnly', { required: true })
const storeOnly = defineModel<boolean>('storeOnly', { required: true })

const emit = defineEmits<{
  /** search asks the parent to read the first page again. */
  search: []
  newOrder: []
}>()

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

function toggleAlert(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  alertOnly.value = event.target.checked
  emit('search')
}

function toggleStore(event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  storeOnly.value = event.target.checked
  emit('search')
}

onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <PageToolbar label="Filtros dos pedidos">
    <form
      class="search"
      role="search"
      @submit.prevent="searchNow"
    >
      <label :for="searchId">Buscar por número ou cliente</label>
      <input
        :id="searchId"
        type="search"
        autocomplete="off"
        :value="query"
        @input="typed"
      >
    </form>
    <div class="checks">
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="alertOnly"
          @change="toggleAlert"
        >
        Só com alerta
      </label>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="storeOnly"
          @change="toggleStore"
        >
        Da loja
      </label>
    </div>
    <template
      v-if="canWrite"
      #end
    >
      <BaseButton
        variant="primary"
        @click="emit('newOrder')"
      >
        Novo pedido
      </BaseButton>
    </template>
  </PageToolbar>
</template>

<style scoped>
.search {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: min(320px, 100%);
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

/* The checkboxes sit level with the search box itself, not with its label. */
.enc-check {
  min-height: var(--enc-control-height, 32px);
}

/* On desktop the wrapper steps aside, so the checkboxes lay out as before. */
.checks {
  display: contents;
}

/* Phone: the search takes the row, then both checkboxes share one row, then the button. */
@media (max-width: 640px) {
  .checks {
    display: flex;
    flex-wrap: wrap;
    gap: 0 16px;
  }
}
</style>
