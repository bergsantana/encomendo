<script setup lang="ts">
/**
 * AnunciosView is the list of the store's ads on Facebook and Instagram
 * (ADR 0043): the status filter, one row per ad with its spend and the result
 * of its kind, "Carregar mais", and "Novo anúncio" for the Dono and the Admin
 * (`ads:manage`). Every role that reads Anúncios (`ads:read`) opens it. What
 * is missing at Meta shows above the list, which stays readable in any
 * connection state. The list is read from Encomendo, so the numbers are the
 * worker's last read ("Atualizado às ..."), never live from Meta.
 */
import { BaseButton, BaseSelect, PageHeader, PageToolbar } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { storeDay } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { formatTime } from '../../atividade/days'
import AdsTabs from '../../campanhas/components/AdsTabs.vue'
import { useAdsSettingsStore } from '../../settings/ads/store'
import AdsTable from '../components/AdsTable.vue'
import PlanUpsell from '../../settings/plan/PlanUpsell.vue'
import ConnectionNotice from '../components/ConnectionNotice.vue'
import { isAdStatus, statusFilters } from '../labels'
import { useAnunciosStore } from '../store'

const store = useAnunciosStore()
const { items, filter, connection, loading, loadingMore, loaded, error, available, hasMore, updatedAt, notice } = storeToRefs(store)
const settings = useAdsSettingsStore()
const { connecting, actionError } = storeToRefs(settings)
const features = useStoreFeaturesStore()
const { timeZone, adsEnabled, campaignsOn } = storeToRefs(features)
const canManage = usePermission('ads:manage')
const canConnect = usePermission('ads:connect')
const router = useRouter()

const today = computed(() => storeDay(timeZone.value))
/** empty is a store with no ad at all: the filter is "Todos" and nothing came. */
const empty = computed(() => loaded.value && items.value.length === 0 && !error.value && filter.value === '')
/** canCreate is false while Meta is known not to be ready: "Novo anúncio" would only end in "Conecte a Meta". */
const canCreate = computed(() => connection.value === null || connection.value.state === 'connected')
const selected = computed({
  get: () => filter.value,
  set: (value: string) => void store.choose(isAdStatus(value) ? value : ''),
})
const updatedText = computed(() => {
  if (!loaded.value || items.value.length === 0 || error.value) return ''
  if (updatedAt.value === null) return 'Os resultados aparecem depois da primeira leitura da Meta.'
  return `Atualizado às ${formatTime(updatedAt.value, timeZone.value)}.`
})
const statusOptions = statusFilters.map((option) => ({ value: option.value, label: option.label }))

onMounted(() => store.open())

// The server turned Meta off while the screen was open: there is nothing left to show. A plan that stops
// including the feature is not that: the screen stays and shows the upsell (PlanUpsell, ADR 0049).
watch(adsEnabled, (enabled, was) => {
  if (was && !enabled) void router.replace({ name: 'hoje' })
})

function newAd(): void {
  void router.push({ name: 'new-ad' })
}
</script>

<template>
  <section class="ads">
    <PageHeader title="Anúncios">
      Anúncios da loja no Facebook e no Instagram.
      <template
        v-if="canManage && !empty"
        #actions
      >
        <BaseButton
          variant="primary"
          :disabled="!canCreate"
          @click="newAd"
        >
          Novo anúncio
        </BaseButton>
      </template>
    </PageHeader>
    <AdsTabs
      v-if="campaignsOn"
      current="ads"
    />

    <PlanUpsell v-if="!available && !features.planIncludes('ads')" />
    <p
      v-else-if="!available"
      role="status"
      class="muted"
    >
      Os anúncios não estão disponíveis agora.
    </p>

    <template v-else>
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>

      <ConnectionNotice
        :connection="connection"
        :can-connect="canConnect"
        :connecting="connecting"
        :error="actionError"
        @connect="settings.connect()"
      />

      <PageToolbar
        v-if="!empty"
        label="Filtro dos anúncios"
      >
        <BaseSelect
          v-model="selected"
          label="Status"
          :options="statusOptions"
        />
      </PageToolbar>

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

      <p
        v-if="loading && items.length === 0"
        role="status"
        class="muted"
      >
        Carregando os anúncios…
      </p>

      <div
        v-else-if="empty"
        class="empty"
      >
        <p>Nenhum anúncio ainda.</p>
        <BaseButton
          v-if="canManage"
          variant="primary"
          :disabled="!canCreate"
          @click="newAd"
        >
          Novo anúncio
        </BaseButton>
      </div>
      <p
        v-else-if="loaded && items.length === 0 && !error"
        role="status"
        class="muted"
      >
        Nenhum anúncio com este status.
      </p>

      <AdsTable
        v-if="items.length > 0"
        :items="items"
        :today="today"
      />

      <BaseButton
        v-if="hasMore"
        :disabled="loadingMore"
        @click="store.loadMore()"
      >
        Carregar mais
      </BaseButton>

      <p
        v-if="updatedText"
        class="muted"
      >
        {{ updatedText }}
      </p>
    </template>
  </section>
</template>

<style scoped>
.ads {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
}

@media (max-width: 640px) {
  .ads,
  .empty {
    align-items: stretch;
  }
}
</style>
