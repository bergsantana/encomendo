<script setup lang="ts">
/**
 * LeadsToolbar is the row above the list of Interessados: "Status", the search
 * ("Buscar por nome ou WhatsApp"), the chip of the ad the list is narrowed to
 * ("Anúncio: {nome} ×") and "Novo interessado" for the roles that write orders.
 * Typing waits a moment before asking for a new page; Enter asks at once.
 */
import { BaseButton, BaseSelect, PageToolbar } from '@encomendo/ui'
import { onBeforeUnmount, useId } from 'vue'

import { statusFilters } from '../labels'

defineProps<{
  canWrite: boolean
  /** ad is the ad whose form the list is narrowed to, or null. */
  ad: { id: string; name: string } | null
}>()

const query = defineModel<string>('query', { required: true })
const status = defineModel<string>('status', { required: true })

const emit = defineEmits<{
  /** search asks the parent to read the first page with the text in the box. */
  search: []
  clearAd: []
  newLead: []
}>()

const searchId = useId()
let timer: ReturnType<typeof setTimeout> | undefined
const options = statusFilters.map((option) => ({ value: option.value, label: option.label }))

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
</script>

<template>
  <PageToolbar label="Filtros dos interessados">
    <BaseSelect
      v-model="status"
      label="Status"
      :options="options"
    />
    <form
      class="search"
      role="search"
      @submit.prevent="searchNow"
    >
      <label :for="searchId">Buscar por nome ou WhatsApp</label>
      <input
        :id="searchId"
        type="search"
        autocomplete="off"
        :value="query"
        @input="typed"
      >
    </form>
    <button
      v-if="ad"
      type="button"
      class="chip"
      title="Tirar o filtro do anúncio"
      @click="emit('clearAd')"
    >
      Anúncio: {{ ad.name }} <span aria-hidden="true">×</span>
    </button>
    <template
      v-if="canWrite"
      #end
    >
      <BaseButton
        variant="primary"
        @click="emit('newLead')"
      >
        Novo interessado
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
.chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: var(--enc-control-height, 32px);
  padding: 0 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
</style>
