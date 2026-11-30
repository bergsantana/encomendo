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
const { entries, filters, team, loading, loadingMore, error, loaded, hasMore, activeFilters } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const { words } = storeToRefs(useWordsStore())
const canRead = usePermission('audit:read')
const router = useRouter()
const sheetOpen = ref(false)

const filterButton = computed(() => (activeFilters.value > 0 ? `Filtrar (${activeFilters.value})` : 'Filtrar'))
const desktopFilters = computed({
  get: () => filters.value,
  set: (next: Filters) => void store.apply(next),
})

onMounted(() => store.open())

watch(canRead, (allowed) => {
  if (!allowed) void router.replace({ name: 'hoje' })
})

async function applySheet(next: Filters): Promise<void> {
  sheetOpen.value = false
  await store.apply(next)
}
</script>

<template>
  <section class="activity">
    <h1>Atividade da loja</h1>
    <p class="muted">
      Quem mudou o quê na loja nos últimos 12 meses.
    </p>

    <div class="filters-row">
      <ActivityFilters
        v-model="desktopFilters"
        :team="team"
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
      <BaseButton @click="store.reload()">
        Tentar de novo
      </BaseButton>
    </div>

    <ActivityList
      v-if="entries.length > 0"
      :entries="entries"
      :assembly="words.assembly"
      :time-zone="timeZone"
    />
    <p
      v-else-if="loading"
      class="muted"
    >
      Carregando a atividade…
    </p>
    <p
      v-else-if="loaded && !error"
      class="muted"
    >
      {{ activeFilters > 0 ? 'Nada encontrado com estes filtros.' : 'Nada mudou neste período.' }}
    </p>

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
