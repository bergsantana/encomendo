<script setup lang="ts">
/**
 * CampanhaView is the page of one campaign (ADR 0043, phase 5). A "Rascunho" is
 * the form, with "Excluir rascunho" for the Dono and the Admin (`ads:manage`);
 * "Enviando" says how far it is, when it waits and why it stopped, and offers
 * "Cancelar envio"; "Enviada" and "Cancelada" say when and by whom. Once it
 * started, "Resultados" shows counts only: the page never lists the people or
 * their numbers. Every role that reads Anúncios (`ads:read`) opens it, without
 * buttons; the API checks every permission again. While it is sending the page
 * reads again every 15 seconds.
 */
import type { Campaign } from '@encomendo/api'
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { formatDate, formatMoney } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { formatTime } from '../../atividade/days'
import ConfirmDialog from '../../anuncios/components/ConfirmDialog.vue'
import AdsTabs from '../components/AdsTabs.vue'
import AudienceSummary from '../components/AudienceSummary.vue'
import CampaignForm from '../components/CampaignForm.vue'
import CampaignResultsPanel from '../components/CampaignResultsPanel.vue'
import CampaignStatusBadge from '../components/CampaignStatusBadge.vue'
import { useCampaignStore } from '../campaignStore'
import { audienceWord, formatCount, peopleWord } from '../labels'

const store = useCampaignStore()
const { campaign, draft, templates, preview, previewing, previewError, loading, loadError, notFound, notice, actionError, conflict, busy, confirming, saving, saveError, saveFieldErrors } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const canManage = usePermission('ads:manage')
const route = useRoute()
const router = useRouter()

const asking = ref<'cancel' | 'delete' | null>(null)
const campaignId = computed(() => String(route.params.campaignId))
const editing = computed(() => canManage.value && campaign.value?.status === 'draft')
let timer: ReturnType<typeof setInterval> | undefined

onMounted(() => {
  void store.open(campaignId.value)
  timer = setInterval(() => {
    if (campaign.value?.status === 'sending') void store.refresh()
  }, 15_000)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  store.leave()
})
watch(campaignId, (id) => {
  if (route.name === 'campaign') void store.open(id)
})
watch(
  () => [draft.value.kind, draft.value.days, draft.value.leadStatus, draft.value.templateId],
  () => {
    if (editing.value) store.audienceChanged()
  },
)

/** progress is "Enviando: {n} de {total}.": `sentSoFar` as the server counts it, or, from a server that does not send it, the people already past their turn. */
function progress(current: Campaign): string {
  const results = current.results
  if (results === undefined) return 'Enviando.'
  return `Enviando: ${formatCount(current.sentSoFar ?? results.recipients - results.waiting)} de ${formatCount(results.recipients)}.`
}

const issueWord = {
  whatsapp_reconnect: 'O envio parou: a Meta pediu para conectar o WhatsApp de novo.',
  billing: 'O envio parou: falta a forma de pagamento na Meta.',
  template_paused: 'O envio parou: o modelo foi pausado pela Meta.',
} as const

/** waitingWord says why a sending campaign waits, by the server's `waitReason`: the 9h to 20h window, or Meta's daily limit. */
function waitingWord(current: Campaign): string | null {
  if (current.nextSendAt === undefined) return null
  if (current.waitReason === 'window') return 'As mensagens saem entre 9h e 20h. Continua às 9h.'
  const when = `${formatDate(current.nextSendAt, timeZone.value)} às ${formatTime(current.nextSendAt, timeZone.value)}`
  return current.waitReason === 'daily_limit' ? `Limite diário da Meta atingido. Continua ${when}.` : `Continua ${when}.`
}

function endedWord(current: Campaign): string {
  const when = formatDate(current.finishedAt ?? current.startedAt ?? current.createdAt, timeZone.value)
  if (current.status === 'sent') return `Enviada em ${when}.`
  if (current.cancelReason === 'whatsapp_disconnected') return 'Cancelada: o WhatsApp foi desconectado.'
  if (current.cancelReason === 'template_disabled') return 'Cancelada: a Meta desativou o modelo.'
  if (current.cancelReason === 'stalled') return 'Cancelada automaticamente: a campanha ficou parada por mais de 30 dias.'
  return `Cancelada em ${when}${current.cancelledBy ? ` por ${current.cancelledBy.name}` : ''}.`
}

async function send(): Promise<void> {
  const id = await store.confirmSend()
  if (id !== null) await store.open(id)
}

async function confirmCancel(): Promise<void> {
  await store.cancel()
  asking.value = null
}

async function confirmDelete(): Promise<void> {
  const done = await store.removeDraft()
  asking.value = null
  if (done) await router.replace({ name: 'campaigns' })
}
</script>

<template>
  <section class="campaign">
    <template v-if="notFound">
      <PageHeader title="Campanha" />
      <p
        role="alert"
        class="error"
      >
        Esta campanha não existe.
      </p>
      <RouterLink
        class="back"
        :to="{ name: 'campaigns' }"
      >
        Voltar para as campanhas
      </RouterLink>
    </template>
    <template v-else-if="campaign === null">
      <PageHeader title="Campanha" />
      <p
        v-if="loadError"
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton
        v-if="loadError"
        @click="store.open(campaignId)"
      >
        Tentar de novo
      </BaseButton>
      <p
        v-else-if="loading"
        role="status"
        class="muted"
      >
        Carregando a campanha…
      </p>
    </template>

    <template v-else>
      <PageHeader :title="campaign.name">
        <template #status>
          <CampaignStatusBadge :status="campaign.status" />
        </template>
        <span class="context">
          <span>{{ audienceWord(campaign.audience) }}</span>
        </span>
        <template
          v-if="canManage && (campaign.status === 'draft' || campaign.status === 'sending')"
          #actions
        >
          <BaseButton
            v-if="campaign.status === 'draft'"
            :disabled="busy"
            @click="asking = 'delete'"
          >
            Excluir rascunho
          </BaseButton>
          <BaseButton
            v-else
            :disabled="busy"
            @click="asking = 'cancel'"
          >
            Cancelar envio
          </BaseButton>
        </template>
      </PageHeader>
      <AdsTabs current="campaigns" />

      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <div
        v-if="actionError && !editing"
        class="alert"
      >
        <p role="alert">
          {{ actionError }}
        </p>
        <BaseButton
          v-if="conflict"
          @click="store.open(campaignId)"
        >
          Recarregar
        </BaseButton>
      </div>

      <div class="pair">
        <div class="template sheet">
          <p>
            <span class="muted">Modelo</span> <strong>{{ campaign.template.name }}</strong>
          </p>
          <p class="bubble">
            {{ campaign.template.preview }}
          </p>
        </div>

        <div
          v-if="!editing && campaign.status === 'draft'"
          class="status sheet"
        >
          <p class="muted">
            Esta campanha ainda não foi enviada.
          </p>
          <AudienceSummary
            :preview="campaign.preview ?? null"
            :loading="false"
            :error="null"
          />
        </div>
        <div
          v-else-if="!editing && campaign.status === 'sending'"
          class="status sheet"
        >
          <p class="strong">
            {{ progress(campaign) }}
          </p>
          <template v-if="campaign.issue">
            <p
              role="alert"
              class="strong error"
            >
              {{ issueWord[campaign.issue] }}
            </p>
            <p class="muted">
              Continua sozinho quando for resolvido.
            </p>
          </template>
          <p
            v-else-if="waitingWord(campaign)"
            class="muted"
          >
            {{ waitingWord(campaign) }}
          </p>
        </div>
        <div
          v-else-if="!editing"
          class="status sheet"
        >
          <p class="strong">
            {{ endedWord(campaign) }}
          </p>
        </div>
      </div>

      <template v-if="editing">
        <div
          v-if="conflict"
          class="alert"
        >
          <BaseButton @click="store.open(campaignId)">
            Recarregar
          </BaseButton>
        </div>
        <CampaignForm
          v-model:draft="draft"
          :templates="templates"
          :form-error="saveError"
          :field-errors="saveFieldErrors"
          :action-error="actionError"
          :saving="saving"
          :sending="busy"
          :preview="preview"
          :previewing="previewing"
          :preview-error="previewError"
          @save="store.save()"
          @send="store.askToSend()"
        />
      </template>

      <CampaignResultsPanel
        v-if="campaign.results"
        :results="campaign.results"
        :time-zone="timeZone"
      />
    </template>

    <ConfirmDialog
      v-if="confirming && preview"
      title="Enviar a campanha?"
      :message="`Enviar para ${peopleWord(preview.recipients)}? Custo estimado: ${formatMoney(preview.estimatedCost.cents, preview.estimatedCost.currency)}, cobrado pela Meta na conta do WhatsApp da loja. Depois de começar, só dá para cancelar o que ainda não saiu.`"
      confirm="Enviar"
      :busy="busy"
      @confirm="send"
      @close="confirming = false"
    />
    <ConfirmDialog
      v-if="asking === 'cancel'"
      title="Cancelar o envio?"
      message="Cancelar o envio? Quem ainda não recebeu não recebe mais. O que já saiu não volta."
      confirm="Cancelar envio"
      :busy="busy"
      @confirm="confirmCancel"
      @close="asking = null"
    />
    <ConfirmDialog
      v-if="asking === 'delete'"
      title="Excluir o rascunho?"
      message="Excluir este rascunho?"
      confirm="Excluir"
      :busy="busy"
      @confirm="confirmDelete"
      @close="asking = null"
    />
  </section>
</template>

<style scoped>
.campaign {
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
.error,
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.context {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.template,
.status {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
/* The model and where the send stands are two sheets, side by side from 900 px. */
.sheet {
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.pair {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
  align-self: stretch;
}
@media (min-width: 900px) {
  .pair {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.bubble {
  max-width: 320px;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface-tint);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.back {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
.campaign > :deep(.results) {
  align-self: stretch;
}

@media (max-width: 640px) {
  .campaign {
    align-items: stretch;
  }
  .sheet {
    padding: 13px 14px;
  }
}
</style>
