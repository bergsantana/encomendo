<script setup lang="ts">
/**
 * InteressadosView is the list of people who left their WhatsApp in a store's
 * Meta form, or whom the team added (ADR 0043, phase 3). Every role that reads
 * orders (`order:read`) opens it; `order:write` also gets "Novo interessado" and
 * "Chamar no WhatsApp". The latest activity is first. The address may bring the
 * filter: Hoje's "Ver" opens it on "Novos" (`?status=new`), and an ad's "Ver
 * interessados" narrows it to that ad (`?adId=`, with `adName` for the chip).
 * Statuses, dates and origins are the server's; the screen adds nothing up.
 */
import type { LeadSummary } from '@encomendo/api'
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { openWhatsapp } from '../../../openLink'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import PlanUpsell from '../../settings/plan/PlanUpsell.vue'
import LeadsTable from '../components/LeadsTable.vue'
import LeadsToolbar from '../components/LeadsToolbar.vue'
import NewLeadDialog from '../components/NewLeadDialog.vue'
import { isLeadStatus } from '../labels'
import { useLeadsStore } from '../store'

const store = useLeadsStore()
const { items, filter, query, ad, loading, loadingMore, loaded, error, available, hasMore, saving, formError, fieldErrors, taken } = storeToRefs(store)
const features = useStoreFeaturesStore()
const { timeZone, adsEnabled } = storeToRefs(features)
const canWrite = usePermission('order:write')
const route = useRoute()
const router = useRouter()

const creating = ref(false)
/** unfiltered is true while nothing narrows the list, so an empty answer means the store has no Interessado at all. */
const unfiltered = computed(() => filter.value === '' && query.value.trim() === '' && ad.value === null)
const empty = computed(() => loaded.value && items.value.length === 0 && !error.value)
const status = computed({
  get: () => filter.value,
  set: (value: string) => void store.choose(isLeadStatus(value) ? value : ''),
})

function start(): Promise<void> {
  const asked = route.query.status
  const adId = route.query.adId
  const adName = route.query.adName
  return store.open({
    status: isLeadStatus(asked) ? asked : undefined,
    adId: typeof adId === 'string' ? adId : undefined,
    adName: typeof adName === 'string' ? adName : undefined,
  })
}

onMounted(start)
// The same screen reads again when its own address changes (the ad's chip taken off); it never reads for the address of another screen.
let ownChange = false
watch(
  () => route.fullPath,
  () => {
    if (route.name !== 'leads') return
    // The chip took the ad off and the store already read again, keeping the other filters: nothing more to read.
    if (ownChange) {
      ownChange = false
      return
    }
    void start()
  },
)

// The server turned Meta off while the screen was open: there is nothing left to show. A plan that stops
// including the feature is not that: the screen stays and shows the upsell (PlanUpsell, ADR 0049).
watch(adsEnabled, (enabled, was) => {
  if (was && !enabled) void router.replace({ name: 'hoje' })
})

function call(lead: LeadSummary): void {
  if (lead.whatsappUrl !== undefined) openWhatsapp(lead.whatsappUrl)
}

function openNew(): void {
  store.forgetDraft()
  creating.value = true
}

async function save(draft: Parameters<typeof store.create>[0]): Promise<void> {
  const madeId = await store.create(draft)
  if (madeId === null) return
  creating.value = false
  await router.push({ name: 'lead', params: { leadId: madeId } })
}

async function openTaken(leadId: string): Promise<void> {
  creating.value = false
  await router.push({ name: 'lead', params: { leadId } })
}

/** dropAd takes the ad's chip off and keeps the status and the search as they are, so the address forgets the ad only. */
async function dropAd(): Promise<void> {
  const rest = Object.fromEntries(Object.entries(route.query).filter(([name]) => name !== 'adId' && name !== 'adName'))
  ownChange = true
  await router.replace({ name: 'leads', query: rest })
  await store.clearAd()
}
</script>

<template>
  <section class="leads">
    <PageHeader title="Interessados">
      Pessoas que pediram contato pelos formulários dos seus anúncios ou que a equipe cadastrou.
    </PageHeader>

    <PlanUpsell v-if="!available && !features.planIncludes('leads')" />
    <p
      v-else-if="!available"
      role="status"
      class="muted"
    >
      Os interessados não estão disponíveis agora.
    </p>

    <template v-else>
      <LeadsToolbar
        v-model:query="query"
        v-model:status="status"
        :can-write="canWrite"
        :ad="ad"
        @search="store.reload()"
        @clear-ad="dropAd"
        @new-lead="openNew"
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

      <p
        v-if="loading && items.length === 0"
        role="status"
        class="muted"
      >
        Carregando os interessados…
      </p>
      <p
        v-else-if="empty"
        role="status"
        class="muted"
      >
        {{ unfiltered ? 'Nenhum interessado ainda. Os contatos dos anúncios com formulário aparecem aqui.' : 'Nenhum interessado encontrado.' }}
      </p>

      <LeadsTable
        v-if="items.length > 0"
        :items="items"
        :can-call="canWrite"
        :time-zone="timeZone"
        @call="call"
      />

      <BaseButton
        v-if="hasMore"
        :disabled="loadingMore"
        @click="store.loadMore()"
      >
        Carregar mais
      </BaseButton>
    </template>

    <NewLeadDialog
      v-if="creating"
      :saving="saving"
      :form-error="formError"
      :field-errors="fieldErrors"
      :taken="taken"
      @save="save"
      @cancel="creating = false"
      @open="openTaken"
    />
  </section>
</template>

<style scoped>
.leads {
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

@media (max-width: 640px) {
  .leads {
    align-items: stretch;
  }
}
</style>
