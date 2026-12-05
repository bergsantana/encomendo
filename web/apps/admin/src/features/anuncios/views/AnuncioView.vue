<script setup lang="ts">
/**
 * AnuncioView is the page of one ad (ADR 0043): its name, status and kind, what
 * it shows, the photo and text as the store wrote them (a preview, not Meta's
 * own render), what the status means, the budget with "Mudar orçamento", and the
 * results by day. The Dono and the Admin (`ads:manage`) also get the actions the
 * status allows: "Enviar para a Meta" and "Excluir rascunho" on a draft, "Pausar"
 * or "Retomar", and "Encerrar", which ask first; the other roles read it with no
 * buttons. Which action is allowed is the server's call: it refuses the rest
 * with a message, and a stale page reads the ad again.
 */
import type { Ad } from '@encomendo/api'
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { formatCivilDate, formatDate, formatMoney, storeDay } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { formatTime } from '../../atividade/days'
import { useAdStore } from '../adStore'
import AdStatusBadge from '../components/AdStatusBadge.vue'
import BudgetDialog from '../components/BudgetDialog.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import ResultsPanel from '../components/ResultsPanel.vue'
import { datesWord, issueMessage, kindWord, targetWord } from '../labels'
import { useAnunciosStore } from '../store'

const store = useAdStore()
const { ad, loading, loadError, notFound, period, periodError, notice, busy, budgetError, minimumText } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const canManage = usePermission('ads:manage')
/** regionWord is "{cidade}, {estado} · {n} km". */
const regionWord = (area: Ad['area']): string => `${area.cityName}${area.region ? `, ${area.region}` : ''} · ${area.radiusKm} km`
const canReadCatalog = usePermission('catalog:read')
const route = useRoute()
const router = useRouter()

const asking = ref<'end' | 'discard' | 'budget' | null>(null)
const adId = computed(() => String(route.params.adId))
const today = computed(() => storeDay(timeZone.value))

onMounted(() => store.open(adId.value))
watch(adId, (id) => void store.open(id))

const updatedText = computed(() => (ad.value?.resultsUpdatedAt === undefined ? '' : `Atualizado às ${formatTime(ad.value.resultsUpdatedAt, timeZone.value)}.`))

/** canChangeBudget is false for an ad that can no longer change: ended or rejected. */
const canChangeBudget = (current: Ad): boolean => current.status !== 'ended' && current.status !== 'rejected'
const canEnd = (current: Ad): boolean => current.status === 'in_review' || current.status === 'active' || current.status === 'paused'

/** budgetLeft is the sentence beside "Mudar orçamento": the changes Meta still allows, or when it allows the next. */
const budgetLeft = computed(() => {
  const current = ad.value
  if (current === null || current.status === 'draft') return ''
  if (current.budgetChangesLeft === 0 && current.nextBudgetChangeAt !== undefined) return `Tente de novo às ${formatTime(current.nextBudgetChangeAt, timeZone.value)}.`
  return `Restam ${current.budgetChangesLeft}.`
})

async function confirmEnd(): Promise<void> {
  await store.end()
  asking.value = null
}

async function confirmDiscard(): Promise<void> {
  const done = await store.discard()
  asking.value = null
  if (done) {
    useAnunciosStore().announce('Rascunho excluído.')
    await router.replace({ name: 'ads' })
  }
}

async function saveBudget(text: string): Promise<void> {
  if (await store.changeBudget(text)) asking.value = null
}

async function openBudget(): Promise<void> {
  asking.value = 'budget'
  await store.loadMinimum()
}

function showPeriod(from: string, to: string): void {
  void store.showPeriod(adId.value, from, to)
}

function newAd(): void {
  void router.push({ name: 'new-ad' })
}
</script>

<template>
  <section class="ad">
    <p
      v-if="notFound"
      role="alert"
      class="error"
    >
      Este anúncio não existe.
    </p>
    <template v-else-if="ad === null">
      <PageHeader title="Anúncio" />
      <p
        v-if="loadError"
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton
        v-if="loadError"
        @click="store.open(adId)"
      >
        Tentar de novo
      </BaseButton>
      <p
        v-else-if="loading"
        role="status"
        class="muted"
      >
        Carregando o anúncio…
      </p>
    </template>

    <template v-else>
      <PageHeader :title="ad.name">
        <template #status>
          <AdStatusBadge :status="ad.status" />
        </template>
        <span class="context">
          <span>{{ kindWord[ad.kind] }}</span>
          <span class="muted">·</span>
          <RouterLink
            v-if="(ad.target.kind === 'item' || ad.target.kind === 'kit') && canReadCatalog"
            :to="{ name: 'catalog' }"
          >
            {{ targetWord(ad.target) }}
          </RouterLink>
          <span v-else>{{ targetWord(ad.target) }}</span>
        </span>
        <template
          v-if="canManage"
          #actions
        >
          <template v-if="ad.status === 'draft'">
            <BaseButton
              variant="primary"
              :disabled="busy"
              @click="store.submit()"
            >
              Enviar para a Meta
            </BaseButton>
            <BaseButton
              :disabled="busy"
              @click="asking = 'discard'"
            >
              Excluir rascunho
            </BaseButton>
          </template>
          <BaseButton
            v-if="ad.status === 'active'"
            variant="primary"
            :disabled="busy"
            @click="store.pause()"
          >
            Pausar
          </BaseButton>
          <BaseButton
            v-if="ad.status === 'paused'"
            variant="primary"
            :disabled="busy"
            @click="store.resume()"
          >
            Retomar
          </BaseButton>
          <BaseButton
            v-if="ad.status === 'rejected'"
            variant="primary"
            @click="newAd"
          >
            Novo anúncio
          </BaseButton>
          <BaseButton
            v-if="canEnd(ad)"
            :disabled="busy"
            @click="asking = 'end'"
          >
            Encerrar
          </BaseButton>
        </template>
      </PageHeader>

      <p
        v-if="notice"
        :role="notice.problem ? 'alert' : 'status'"
        class="strong"
        :class="{ error: notice.problem }"
      >
        {{ notice.text }}
      </p>
      <p
        v-if="loadError"
        role="alert"
        class="strong error"
      >
        {{ loadError }}
      </p>

      <div
        class="status"
        :class="{ 'status--rejected': ad.status === 'rejected' }"
      >
        <template v-if="ad.status === 'draft'">
          <p>Este anúncio ainda não foi para a Meta.</p>
        </template>
        <template v-else-if="ad.status === 'in_review'">
          <p class="strong">
            Em análise pela Meta
          </p>
          <p>A Meta analisa cada anúncio antes de mostrar, em geral em até 24 horas.</p>
        </template>
        <template v-else-if="ad.status === 'active'">
          <p>{{ ad.schedule.start > today ? `Começa em ${formatCivilDate(ad.schedule.start)}.` : 'No ar.' }}</p>
        </template>
        <template v-else-if="ad.status === 'paused'">
          <p>Pausado. Não gasta enquanto estiver pausado.</p>
        </template>
        <template v-else-if="ad.status === 'rejected'">
          <p class="strong error">
            Recusado pela Meta: {{ ad.rejectionReason }}
          </p>
          <p>Um anúncio recusado não pode ser alterado. Crie um novo anúncio com outra foto ou outro texto.</p>
        </template>
        <template v-else>
          <p>Encerrado em {{ formatDate(ad.endedAt ?? ad.updatedAt, timeZone) }}.</p>
        </template>
        <p
          v-if="ad.issue"
          role="alert"
          class="strong error"
        >
          {{ issueMessage[ad.issue] }}
        </p>
      </div>

      <div class="sheets">
        <PageSection
          title="Anúncio"
          surface
        >
          <div class="preview">
            <img
              v-if="ad.photo.url"
              class="photo"
              :src="ad.photo.url"
              alt=""
            >
            <div class="preview__text">
              <p class="text">
                {{ ad.text }}
              </p>
              <p v-if="ad.headline">
                <span class="muted">Título</span> <strong>{{ ad.headline }}</strong>
              </p>
              <p v-if="ad.welcomeMessage">
                <span class="muted">Mensagem de boas-vindas</span> {{ ad.welcomeMessage }}
              </p>
              <p v-if="ad.leadForm">
                <span class="muted">Formulário</span> Nome e WhatsApp{{ ad.leadForm.asksEmail ? ', e-mail' : '' }}{{ ad.leadForm.asksOptIn ? ' e a pergunta sobre novidades pelo WhatsApp' : '' }}
              </p>
              <RouterLink
                v-if="ad.leadForm && ad.status !== 'draft'"
                class="leads-link"
                :to="{ name: 'leads', query: { adId: ad.id, adName: ad.name } }"
              >
                Ver interessados
              </RouterLink>
            </div>
          </div>
        </PageSection>

        <PageSection
          title="Orçamento"
          surface
        >
          <dl class="budget">
            <div>
              <dt>Por dia</dt>
              <dd class="enc-number strong">
                {{ formatMoney(ad.dailyBudget.cents, ad.dailyBudget.currency) }} por dia
              </dd>
            </div>
            <div>
              <dt>Região</dt>
              <dd>{{ regionWord(ad.area) }}</dd>
            </div>
            <div>
              <dt>Datas</dt>
              <dd>{{ datesWord(ad.schedule) }}</dd>
            </div>
            <div v-if="ad.plan">
              <dt>Plano</dt>
              <dd class="enc-number">
                Até {{ formatMoney(ad.plan.total.cents, ad.plan.total.currency) }} em {{ ad.plan.days === 1 ? '1 dia' : `${ad.plan.days} dias` }}
              </dd>
            </div>
          </dl>
          <div
            v-if="canManage && canChangeBudget(ad)"
            class="budget-action"
          >
            <BaseButton
              :disabled="busy || ad.budgetChangesLeft === 0"
              @click="openBudget"
            >
              Mudar orçamento
            </BaseButton>
            <p
              v-if="ad.status !== 'draft'"
              class="muted"
            >
              A Meta permite mudar o orçamento 4 vezes por hora. {{ budgetLeft }}
            </p>
          </div>
        </PageSection>

        <PageSection
          v-if="ad.status !== 'draft'"
          class="results"
          title="Resultados"
          surface
        >
          <ResultsPanel
            :ad="ad"
            :custom="period !== null"
            :period-error="periodError"
            :updated-text="updatedText"
            @period="showPeriod"
            @reset="store.lastThirtyDays(adId)"
          />
        </PageSection>
      </div>

      <ConfirmDialog
        v-if="asking === 'end'"
        title="Encerrar o anúncio?"
        message="Encerrar o anúncio? Ele para de vez e não pode ser retomado. Os resultados continuam aqui."
        confirm="Encerrar"
        :busy="busy"
        @confirm="confirmEnd"
        @close="asking = null"
      />
      <ConfirmDialog
        v-if="asking === 'discard'"
        title="Excluir este rascunho?"
        message="Excluir este rascunho?"
        confirm="Excluir"
        :busy="busy"
        @confirm="confirmDiscard"
        @close="asking = null"
      />
      <BudgetDialog
        v-if="asking === 'budget'"
        :initial="store.startingBudget()"
        :minimum-text="minimumText"
        :error="budgetError"
        :busy="busy"
        @save="saveBudget"
        @close="asking = null"
      />
    </template>
  </section>
</template>

<style scoped>
.leads-link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
.ad {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
  width: 100%;
}
p,
dl,
dd {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
.context {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-2);
}
.status {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  align-self: stretch;
  padding: var(--enc-space-3) var(--enc-space-4);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
/* A refusal sits next to its way out ("Novo anúncio" in the header), in the alert colours. */
.status--rejected {
  border-color: var(--enc-status-alert-text);
  background: var(--enc-status-alert-fill);
}
/* The ad and its budget sit side by side from 1100 px; the results, which read across, take the whole row. */
.sheets {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
  align-self: stretch;
}
@media (min-width: 1100px) {
  .sheets {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .sheets > .results {
    grid-column: 1 / -1;
  }
}
.preview {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-3) var(--enc-space-4);
}
.photo {
  width: 160px;
  height: 160px;
  border-radius: var(--enc-radius-card);
  object-fit: cover;
}
.preview__text {
  display: flex;
  flex: 1 1 240px;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
}
.text {
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.budget {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-3) var(--enc-space-5);
}
.budget dt {
  color: var(--enc-ink-secondary);
}
.budget-action {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}

@media (max-width: 640px) {
  .ad {
    align-items: stretch;
  }
  .photo {
    width: 100%;
    height: auto;
    max-height: 240px;
  }
}
</style>
