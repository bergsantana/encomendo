<script setup lang="ts">
/**
 * ProducaoPage is Produção: the tabs "Quadro" and "Semanas", the filter
 * "Todos" / "Minhas", this week's capacity above the board it limits, the sheets "Com defeito" and "Escolher responsável",
 * and what the last move did. `?tab=` keeps the tab. Every role reads it
 * (`order:read`); only `production:write` sees the moves and only
 * `production:assign` chooses the responsável, and the API checks both again.
 * It is built at workshop sizes on a phone or tablet (`enc-workshop`, up to
 * 1023 px): 18 px text and 56 px targets, for hands in the workshop; a desktop
 * uses the admin sizes. With Produção turned off, even while
 * the screen was open, it says so and leads to Hoje.
 */
import type { ProductionJob } from '@encomendo/api'
import { BaseButton, PageHeader, PageToolbar } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, ref, useId, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import CatalogTabs from '../../catalogo/components/CatalogTabs.vue'
import AssigneeSheet from '../components/AssigneeSheet.vue'
import CapacityPanel from '../components/CapacityPanel.vue'
import DefectSheet from '../components/DefectSheet.vue'
import ProductionBoard from '../components/ProductionBoard.vue'
import WeeksView from '../components/WeeksView.vue'
import { isEmpty } from '../board'
import { emptyBoardMessage, loadingMessage, productionOffMessage } from '../labels'
import { type JobFilter, type ProducaoTab, useProducaoStore } from '../store'

const store = useProducaoStore()
const {
  canWrite,
  canAssign,
  canConfigure,
  myId,
  disabled,
  notice,
  problem,
  busy,
  board,
  loaded,
  loadError,
  filter,
  defectError,
  team,
  teamLoaded,
  teamLoading,
  teamError,
  weeks,
  weeksLoading,
  weeksError,
} = storeToRefs(store)
const route = useRoute()
const router = useRouter()
const group = useId()

/** Sheet is the sheet that is open: which one, and the job it is about. */
type Sheet = { kind: 'defect'; job: ProductionJob } | { kind: 'assign'; job: ProductionJob }
const sheet = ref<Sheet | null>(null)

const tabs: { id: ProducaoTab; label: string }[] = [
  { id: 'quadro', label: 'Quadro' },
  { id: 'semanas', label: 'Semanas' },
]
const filters: { value: JobFilter; label: string }[] = [
  { value: 'all', label: 'Todos' },
  { value: 'mine', label: 'Minhas' },
]

/** tab is the one `?tab=` names; anything else is Quadro. */
const tab = computed<ProducaoTab>({
  get: () => tabs.find((candidate) => candidate.id === route.query.tab)?.id ?? 'quadro',
  set: (id) => void router.replace({ name: 'production', query: id === 'quadro' ? {} : { tab: id } }),
})

// Every time a tab is shown it reads its own data again: another device may have moved the jobs meanwhile.
watch(
  tab,
  (shown) => {
    sheet.value = null
    void (shown === 'quadro' ? store.open() : store.openWeeks())
  },
  { immediate: true },
)

// The capacity of this week sits above the board, so it is read with the board and again after every read of it
// (a move changes the units a week uses). Semanas reads its own weeks when it is shown.
watch(board, () => tab.value === 'quadro' && void store.loadWeeks(true))

/** firstStage is where "Com defeito" sends a job back to. */
const firstStage = computed(() => board.value?.stages[0]?.name ?? '')

function closeSheet(): void {
  sheet.value = null
  store.clearProblem()
}

/** reload is "Recarregar": the job changed under the person, so the board is read again and the sheet dropped. */
function reload(): void {
  sheet.value = null
  void store.reload()
}

function openDefect(job: ProductionJob): void {
  store.clearDefect()
  sheet.value = { kind: 'defect', job }
}

function openAssign(job: ProductionJob): void {
  store.clearProblem()
  sheet.value = { kind: 'assign', job }
  void store.loadTeam()
}

/** done closes the sheet when its write went through; a refusal leaves it open with its message. */
async function done(write: Promise<boolean>): Promise<void> {
  if (await write) sheet.value = null
}

// The sheet's own job is read here, not in the template, where a closure cannot keep the narrowing of `sheet`.
function submitDefect(note: string): Promise<void> {
  const open = sheet.value
  return open?.kind === 'defect' ? done(store.reportDefect(open.job, note)) : Promise.resolve()
}

function pick(member: { userId: string; name: string }): Promise<void> {
  const open = sheet.value
  return open?.kind === 'assign' ? done(store.assign(open.job, member)) : Promise.resolve()
}
</script>

<template>
  <section class="producao enc-workshop">
    <PageHeader title="Produção" />

    <section
      v-if="disabled"
      class="off"
    >
      <p role="status">
        {{ productionOffMessage }}
      </p>
      <RouterLink
        :to="{ name: 'hoje' }"
        class="enc-link-button"
      >
        Ir para Hoje
      </RouterLink>
    </section>

    <template v-else>
      <p
        v-if="notice"
        role="status"
        class="notice"
      >
        {{ notice }}
      </p>
      <div
        v-if="problem && !sheet"
        class="alert"
      >
        <p role="alert">
          {{ problem.text }}
        </p>
        <BaseButton
          v-if="problem.stale"
          @click="store.reload()"
        >
          Recarregar
        </BaseButton>
      </div>

      <CatalogTabs
        v-model="tab"
        :tabs="tabs"
        label="Produção"
      />

      <div
        v-if="tab === 'quadro'"
        id="panel-quadro"
        role="tabpanel"
        aria-labelledby="tab-quadro"
        class="panel"
      >
        <CapacityPanel
          v-if="weeks"
          :weeks="weeks"
          :can-configure="canConfigure"
          @see-weeks="tab = 'semanas'"
        />

        <PageToolbar label="Filtros do quadro">
          <fieldset class="filter">
            <legend class="enc-visually-hidden">
              Filtrar os trabalhos
            </legend>
            <label
              v-for="choice in filters"
              :key="choice.value"
              class="enc-check"
            >
              <input
                type="radio"
                :name="group"
                :value="choice.value"
                :checked="filter === choice.value"
                @change="store.setFilter(choice.value)"
              >
              {{ choice.label }}
            </label>
          </fieldset>
        </PageToolbar>

        <div
          v-if="loadError"
          class="alert"
        >
          <p role="alert">
            {{ loadError }}
          </p>
          <BaseButton @click="store.load()">
            Tentar de novo
          </BaseButton>
        </div>
        <p
          v-else-if="!loaded"
          class="muted"
        >
          {{ loadingMessage }}
        </p>
        <template v-if="board">
          <p
            v-if="isEmpty(board)"
            class="muted"
          >
            {{ emptyBoardMessage }}
          </p>
          <ProductionBoard
            :board="board"
            :can-write="canWrite"
            :can-assign="canAssign"
            :my-id="myId"
            :busy="busy"
            @start="store.start($event)"
            @next="store.next($event)"
            @previous="store.previous($event)"
            @ok="store.finishOk($event)"
            @defect="openDefect"
            @choose="openAssign"
            @unassign="store.assign($event, null)"
            @take="store.take($event)"
            @drop="store.drop($event)"
          />
        </template>
      </div>

      <div
        v-else
        id="panel-semanas"
        role="tabpanel"
        aria-labelledby="tab-semanas"
        class="panel"
      >
        <WeeksView
          :weeks="weeks"
          :loading="weeksLoading"
          :error="weeksError"
          :can-configure="canConfigure"
          @retry="store.loadWeeks()"
        />
      </div>

      <DefectSheet
        v-if="sheet?.kind === 'defect'"
        :name="sheet.job.name"
        :first="firstStage"
        :note-error="defectError"
        :problem="problem"
        :busy="busy.includes(sheet.job.orderItemId)"
        @submit="submitDefect"
        @reload="reload"
        @close="closeSheet"
      />
      <AssigneeSheet
        v-else-if="sheet?.kind === 'assign'"
        :name="sheet.job.name"
        :team="team"
        :loaded="teamLoaded"
        :loading="teamLoading"
        :error="teamError"
        :problem="problem"
        :current-id="sheet.job.assignee?.id ?? null"
        :busy="busy.includes(sheet.job.orderItemId)"
        @pick="pick"
        @retry="store.loadTeam()"
        @reload="reload"
        @close="closeSheet"
      />
    </template>
  </section>
</template>

<style scoped>
.producao {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
  min-width: 0;
}
p {
  margin: 0;
}
.panel {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
  min-width: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.notice {
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.alert p {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.filter {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  margin: 0;
  padding: 0;
  border: 0;
}
.off {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
}
.enc-link-button {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
