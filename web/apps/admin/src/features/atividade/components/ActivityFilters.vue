<script setup lang="ts">
/**
 * ActivityFilters are the four filters of Atividade: "Área", "Pessoa" (the
 * team, then "O sistema", "A página da loja" and "O cliente"), "De" and "Até",
 * and "Limpar filtros". It only edits the filters it is given: the screen
 * decides when they apply (at once on a desktop, on "Ver resultados" in the
 * phone's sheet).
 */
import type { Member } from '@encomendo/api'
import { BaseButton, BaseInput, BaseSelect, type SelectOption } from '@encomendo/ui'
import { computed } from 'vue'

import { areaLabels, areaOrder } from '../areas'
import { type ActivityFilters, isArea, memberPerson, noFilters } from '../store'

const props = defineProps<{
  team: readonly Member[]
  /** dateError is the message of a refused period; it sits under "Até". */
  dateError?: string | null
}>()

const filters = defineModel<ActivityFilters>({ required: true })

const areaOptions = computed<SelectOption[]>(() => [{ value: '', label: 'Todas' }, ...areaOrder.map((area) => ({ value: area, label: areaLabels[area] }))])
const personOptions = computed<SelectOption[]>(() => [
  { value: '', label: 'Todas' },
  ...props.team.map((member) => ({ value: memberPerson(member), label: member.name })),
  { value: 'system', label: 'O sistema' },
  { value: 'store', label: 'A página da loja' },
  { value: 'client', label: 'O cliente' },
])

const area = computed({
  get: () => filters.value.area,
  set: (value: string) => {
    if (value === '' || isArea(value)) filters.value = { ...filters.value, area: value }
  },
})
const person = computed({
  get: () => filters.value.person,
  set: (value: string) => (filters.value = { ...filters.value, person: value }),
})
const from = computed({
  get: () => filters.value.from,
  set: (value: string) => (filters.value = { ...filters.value, from: value }),
})
const to = computed({
  get: () => filters.value.to,
  set: (value: string) => (filters.value = { ...filters.value, to: value }),
})
</script>

<template>
  <div class="filters">
    <BaseSelect
      v-model="area"
      label="Área"
      :options="areaOptions"
    />
    <BaseSelect
      v-model="person"
      label="Pessoa"
      :options="personOptions"
    />
    <BaseInput
      v-model="from"
      type="date"
      label="De"
    />
    <BaseInput
      v-model="to"
      type="date"
      label="Até"
      :error="dateError ?? null"
    />
    <BaseButton @click="filters = { ...noFilters }">
      Limpar filtros
    </BaseButton>
  </div>
</template>

<style scoped>
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: 12px;
}

/* Phone: one column of full-width fields inside the "Filtros" sheet. */
@media (max-width: 640px) {
  .filters {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
