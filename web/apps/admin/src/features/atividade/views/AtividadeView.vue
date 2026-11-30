<script setup lang="ts">
/**
 * AtividadeView is "Atividade da loja": who changed what in the last 12
 * months, for the Dono and the Admin (`audit:read`). Filters sit in a row on
 * a desktop and behind "Filtrar", in a full-screen sheet, on a phone. When a
 * change takes the permission away from the member, they are sent to Hoje.
 */
import { BaseButton } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { useWordsStore } from '../../../words'
import ActivityFilters from '../components/ActivityFilters.vue'
import ActivityList from '../components/ActivityList.vue'
import FiltersSheet from '../components/FiltersSheet.vue'
import { type ActivityFilters as Filters, useActivityStore } from '../store'

const store = useActivityStore()
const { entries, filters, team, loading, loadingMore, error, dateError, loaded, hasMore, activeFilters } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const { words } = storeToRefs(useWordsStore())
const canRead = usePermission('audit:read')
const router = useRouter()
const sheetOpen = ref(false)

const filterButton = computed(() => (activeFilters.value > 0 ? `Filtrar (${activeFilters.value})` : 'Filtrar'))
/** statusText is what the live region says: the wait, or that nothing was found; empty when the list speaks for itself. */
const statusText = computed(() => {
  if (entries.value.length > 0) return ''
  if (loading.value) return 'Carregando a atividade…'
  if (!loaded.value || error.value !== null || dateError.value !== null) return ''
  return activeFilters.value > 0 ? 'Nada encontrado com estes filtros.' : 'Nada mudou neste período.'
})
const desktopFilters = computed({
  get: () => filters.value,
  set: (next: Filters) => void store.apply(next),
})

onMounted(() => store.open())

watch(canRead, (allowed) => {
  if (!allowed) void router.replace({ name: 'hoje' })
})

// A refused period keeps the sheet open, with the message in it, instead of hiding it behind the list.
async function applySheet(next: Filters): Promise<void> {
  await store.apply(next)
  if (dateError.value === null) sheetOpen.value = false
}
</script>

<template>
  <section class="activity">
    <div class="intro">
      <h1>Atividade da loja</h1>
      <p class="muted">
        Quem mudou o quê na loja nos últimos 12 meses.
      </p>
      <!-- Always in the page, so a screen reader hears the text arrive: loading, or nothing found. -->
      <p
        role="status"
        class="muted"
      >
        {{ statusText }}
      </p>
    </div>

    <div class="filters-row">
      <ActivityFilters
        v-model="desktopFilters"
        :team="team"
        :date-error="dateError"
      />
    </div>
    <BaseButton
      class="filter-button"
      @click="sheetOpen = true"
    >
      {{ filterButton }}
    </BaseButton>
    <FiltersSheet
      v-if="sheetOpen"
      :filters="filters"
      :team="team"
      :date-error="dateError"
      @apply="applySheet"
      @close="sheetOpen = false"
    />

    <div
      v-if="error"
      class="alert"
    >
      <p role="alert">
        {{ error }}
      </p>
      <BaseButton @click="store.retry()">
        Tentar de novo
      </BaseButton>
    </div>

    <ActivityList
      v-if="entries.length > 0"
      :entries="entries"
      :assembly="words.assembly"
      :time-zone="timeZone"
    />

    <BaseButton
      v-if="hasMore"
      :disabled="loadingMore"
      @click="store.loadMore()"
    >
      Carregar mais
    </BaseButton>
  </section>
</template>

<style scoped>
.activity {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 16px;
}
h1,
p {
  margin: 0;
}
.intro {
  display: flex;
  flex-direction: column;
  gap: 0;
}
.intro > h1 {
  margin-bottom: 4px;
}
.muted {
  color: var(--enc-ink-secondary);
}
.filter-button {
  display: none;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

/* Phone: the filters leave the page for the "Filtros" sheet, and the pieces take the full width. */
@media (max-width: 640px) {
  .activity {
    align-items: stretch;
  }
  .filters-row {
    display: none;
  }
  .filter-button {
    display: block;
  }
}
</style>
