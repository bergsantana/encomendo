<script setup lang="ts">
/**
 * FiltersSheet is the phone's "Filtros": the same four filters as the
 * desktop row, in a full-screen sheet. Changes stay in the sheet until "Ver
 * resultados"; "Fechar" leaves them behind.
 */
import type { Member } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref } from 'vue'

import type { ActivityFilters as Filters } from '../store'
import ActivityFilters from './ActivityFilters.vue'

const props = defineProps<{
  filters: Filters
  team: readonly Member[]
  /** dateError keeps a refused period in front of the client: the sheet stays open until it is fixed. */
  dateError?: string | null
}>()

const emit = defineEmits<{
  /** apply carries the filters to read; the screen closes the sheet. */
  apply: [filters: Filters]
  close: []
}>()

const draft = ref<Filters>({ ...props.filters })
</script>

<template>
  <BaseDialog
    title="Filtros"
    @close="emit('close')"
  >
    <ActivityFilters
      v-model="draft"
      :team="team"
      :date-error="dateError"
    />
    <div class="enc-sheet-actions">
      <BaseButton
        variant="primary"
        @click="emit('apply', draft)"
      >
        Ver resultados
      </BaseButton>
      <BaseButton @click="emit('close')">
        Fechar
      </BaseButton>
    </div>
  </BaseDialog>
</template>
