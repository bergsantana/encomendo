<script setup lang="ts">
/**
 * CampanhasView is the tab "Campanhas de WhatsApp" of Anúncios (ADR 0043, phase
 * 5): messages of news sent from the store's own WhatsApp number to the people
 * who asked for them. It lists the campaigns under a status filter, with "Nova
 * campanha" for the Dono and the Admin (`ads:manage`), and holds the section
 * "Modelos de mensagem". Every role that reads Anúncios (`ads:read`) opens it.
 * What is missing at the WhatsApp shows above the list, which stays readable in
 * any connection state. With WhatsApp campaigns off on the server the API
 * answers 404 and the screen says they are not available.
 */
import { BaseButton, BaseSelect, PageHeader, PageToolbar } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import AdsTabs from '../components/AdsTabs.vue'
import CampaignsTable from '../components/CampaignsTable.vue'
import WhatsAppNotice from '../components/WhatsAppNotice.vue'
import PlanUpsell from '../../settings/plan/PlanUpsell.vue'
import { campaignFilters, isCampaignStatus } from '../labels'
import { useCampanhasStore } from '../store'
import TemplatesSection from './TemplatesSection.vue'

const store = useCampanhasStore()
const { items, filter, account, loading, loadingMore, loaded, error, available, hasMore, notice } = storeToRefs(store)
const features = useStoreFeaturesStore()
const { timeZone, adsEnabled } = storeToRefs(features)
const canManage = usePermission('ads:manage')
const canConnect = usePermission('ads:connect')
const router = useRouter()

/** canCreate is false while the WhatsApp was never connected: a campaign would have no template to send. */
const canCreate = computed(() => account.value === null || account.value.state !== 'none')
/** empty is a store with no campaign at all: the filter is "Todas" and nothing came. */
const empty = computed(() => loaded.value && items.value.length === 0 && !error.value && filter.value === '')
const selected = computed({
  get: () => filter.value,
  set: (value: string) => void store.choose(isCampaignStatus(value) ? value : ''),
})
const statusOptions = campaignFilters.map((option) => ({ value: option.value, label: option.label }))

onMounted(() => store.open())

// The server turned Meta off while the screen was open: there is nothing left to show. A plan that stops
// including the feature is not that: the screen stays and shows the upsell (PlanUpsell, ADR 0049).
watch(adsEnabled, (enabled, was) => {
  if (was && !enabled) void router.replace({ name: 'hoje' })
})

function newCampaign(): void {
  void router.push({ name: 'new-campaign' })
}
</script>

<template>
  <section class="campaigns">
    <PageHeader title="Anúncios">
      Mensagens de novidades para quem pediu para receber.
      <template
        v-if="canManage && !empty && available"
        #actions
      >
        <BaseButton
          variant="primary"
          :disabled="!canCreate"
          @click="newCampaign"
        >
          Nova campanha
        </BaseButton>
      </template>
    </PageHeader>
    <AdsTabs current="campaigns" />

    <PlanUpsell v-if="!available && !features.planIncludes('campaigns')" />
    <p
      v-else-if="!available"
      role="status"
      class="muted"
    >
      As campanhas de WhatsApp não estão disponíveis agora.
    </p>

    <template v-else>
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>

      <WhatsAppNotice
        :account="account"
        :can-connect="canConnect"
      />

      <PageToolbar
        v-if="!empty"
        label="Filtro das campanhas"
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
        Carregando as campanhas…
      </p>
      <div
        v-else-if="empty"
        class="empty"
      >
        <p>Nenhuma campanha ainda.</p>
        <BaseButton
          v-if="canManage"
          variant="primary"
          :disabled="!canCreate"
          @click="newCampaign"
        >
          Nova campanha
        </BaseButton>
      </div>
      <p
        v-else-if="loaded && items.length === 0 && !error"
        role="status"
        class="muted"
      >
        Nenhuma campanha com este status.
      </p>

      <CampaignsTable
        v-if="items.length > 0"
        :items="items"
        :time-zone="timeZone"
      />

      <BaseButton
        v-if="hasMore"
        :disabled="loadingMore"
        @click="store.loadMore()"
      >
        Carregar mais
      </BaseButton>

      <TemplatesSection />
    </template>
  </section>
</template>

<style scoped>
.campaigns {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
.campaigns > :deep(.enc-section) {
  align-self: stretch;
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
  .campaigns,
  .empty {
    align-items: stretch;
  }
}
</style>
