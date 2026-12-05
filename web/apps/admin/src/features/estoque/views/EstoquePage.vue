<script setup lang="ts">
/**
 * EstoquePage is Estoque: the tabs "Itens" and "Contagem", the sheets that
 * change one item, and what the last action did. `?tab=` keeps the tab. Every
 * role reads it (`order:read`); only `inventory:adjust` (owner, admin) sees
 * the actions and "Contagem", and the API checks the permission again. With
 * Estoque turned off, even while the screen was open, it says so and leads
 * to Hoje.
 */
import type { StockItem } from '@encomendo/api'
import { PageHeader, useHoldSheet } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import CatalogTabs from '../../catalogo/components/CatalogTabs.vue'
import AdjustSheet from '../components/AdjustSheet.vue'
import CountPage from '../components/CountPage.vue'
import EntrySheet from '../components/EntrySheet.vue'
import ItemsTab from '../components/ItemsTab.vue'
import MinimumSheet from '../components/MinimumSheet.vue'
import MovementsSheet from '../components/MovementsSheet.vue'
import RestockSheet from '../components/RestockSheet.vue'
import { stockOffMessage } from '../labels'
import { type AdjustDraft, type EntryDraft, type EstoqueTab, useEstoqueStore } from '../store'

const store = useEstoqueStore()
const {
  canAdjust,
  disabled,
  notice,
  items,
  review,
  loaded,
  loading,
  loadError,
  query,
  filter,
  saving,
  sheetError,
  sheetFieldErrors,
  sheetConflict,
  candidates,
  candidatesLoading,
  candidatesError,
  targetLoading,
  entryTarget,
  restockInfo,
  movementsOf,
  movements,
  movementsCursor,
  movementsLoaded,
  movementsLoading,
  movementsError,
  countItems,
  countLoaded,
  countLoading,
  countError,
  countNotice,
  typed,
  rowErrors,
  countSaving,
  countQuery,
  diffs,
} = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const route = useRoute()
const router = useRouter()

/** Sheet is the sheet that is open: which one, and the item it is about. */
type Sheet =
  | { kind: 'entry'; preset: StockItem | null }
  | { kind: 'adjust'; item: StockItem }
  | { kind: 'movements'; item: StockItem }
  | { kind: 'minimum'; item: StockItem }
  | { kind: 'restock'; item: StockItem }
const sheet = ref<Sheet | null>(null)

const tabs = computed<{ id: EstoqueTab; label: string }[]>(() => [{ id: 'itens', label: 'Itens' }, ...(canAdjust.value ? [{ id: 'contagem' as const, label: 'Contagem' }] : [])])

/** tab is the one `?tab=` names; anything else, and Contagem for a role that cannot count, is the first. */
const tab = computed<EstoqueTab>({
  get: () => tabs.value.find((candidate) => candidate.id === route.query.tab)?.id ?? 'itens',
  set: (id) => void router.replace({ name: 'stock', query: id === 'itens' ? {} : { tab: id } }),
})

// Contagem has its own sticky save bar at the bottom, so the phone's bottom navigation bar steps aside while it shows.
useHoldSheet(() => tab.value === 'contagem')

// Every time a tab is shown it reads its own data again: another device may have changed the stock meanwhile.
// Hoje's "Estoque baixo" opens Itens on that filter (`?filter=low`), and its "Repor estoque" also names the item (`?repor=`).
watch(
  tab,
  async (shown) => {
    sheet.value = null
    if (shown !== 'itens') {
      void store.openCount()
      return
    }
    if (route.query.filter === 'low') filter.value = 'low'
    await store.open()
    await openRestockFromLink()
  },
  { immediate: true },
)

/** openRestockFromLink opens "Repor estoque" for the item `?repor=` names, once the list is read, and forgets the link so a reload does not open it again. */
async function openRestockFromLink(): Promise<void> {
  const wanted = route.query.repor
  if (typeof wanted !== 'string' || !canAdjust.value) return
  const found = items.value.find((candidate) => candidate.id === wanted)
  await router.replace({ name: 'stock', query: route.query.filter === 'low' ? { filter: 'low' } : {} })
  if (found !== undefined) openRestock(found)
}

function closeSheet(): void {
  if (sheet.value?.kind === 'movements') store.closeMovements()
  sheet.value = null
}

/** reload is "Recarregar": the item changed under the sheet, so read the list again and drop the sheet. */
function reload(): void {
  closeSheet()
  void store.load()
}

function openEntry(item: StockItem | null): void {
  sheet.value = { kind: 'entry', preset: item }
  void store.openEntry(item === null ? null : item.catalogItemId)
}

function openAdjust(item: StockItem): void {
  store.clearSheet()
  sheet.value = { kind: 'adjust', item }
}

function openMinimum(item: StockItem): void {
  store.clearSheet()
  sheet.value = { kind: 'minimum', item }
}

function openRestock(item: StockItem): void {
  store.clearSheet()
  sheet.value = { kind: 'restock', item }
  void store.openRestock(item)
}

function openMovements(item: StockItem): void {
  sheet.value = { kind: 'movements', item }
  void store.openMovements(item)
}

/** done closes the sheet when its write went through; a refusal leaves it open with its message. */
async function done(write: Promise<boolean>): Promise<void> {
  if (await write) sheet.value = null
}

// The sheet's own item is read here, not in the template, where a closure cannot keep the narrowing of `sheet`.
function submitEntry(draft: EntryDraft): Promise<void> {
  return done(store.recordEntry(draft))
}

function submitAdjust(draft: AdjustDraft): Promise<void> {
  const open = sheet.value
  return open?.kind === 'adjust' ? done(store.adjust(open.item, draft)) : Promise.resolve()
}

function submitMinimum(text: string): Promise<void> {
  const open = sheet.value
  return open?.kind === 'minimum' ? done(store.saveMinimum(open.item, text)) : Promise.resolve()
}

function submitRestock(quantity: string): Promise<void> {
  const open = sheet.value
  return open?.kind === 'restock' ? done(store.addToCompras(open.item, quantity)) : Promise.resolve()
}
</script>

<template>
  <section
    class="estoque"
    :class="{ 'is-count': tab === 'contagem' }"
  >
    <PageHeader title="Estoque" />

    <section
      v-if="disabled"
      class="off"
    >
      <p role="status">
        {{ stockOffMessage }}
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
        {{ notice.text }}
        <RouterLink
          v-if="notice.seeInCompras && canAdjust"
          :to="{ name: 'purchasing' }"
        >
          Ver em Compras
        </RouterLink>
      </p>

      <CatalogTabs
        v-if="tabs.length > 1"
        v-model="tab"
        :tabs="tabs"
        label="Estoque"
      />

      <div
        v-if="tab === 'itens'"
        id="panel-itens"
        role="tabpanel"
        aria-labelledby="tab-itens"
        class="panel"
      >
        <ItemsTab
          :items="items"
          :review="review"
          :loaded="loaded"
          :loading="loading"
          :error="loadError"
          :query="query"
          :filter="filter"
          :can-adjust="canAdjust"
          @search="store.search($event)"
          @filter="store.setFilter($event)"
          @entry="openEntry"
          @adjust="openAdjust"
          @movements="openMovements"
          @minimum="openMinimum"
          @restock="openRestock"
          @retry="store.load()"
        />
      </div>

      <div
        v-else
        id="panel-contagem"
        role="tabpanel"
        aria-labelledby="tab-contagem"
        class="panel"
      >
        <CountPage
          v-model:query="countQuery"
          :items="countItems"
          :typed="typed"
          :row-errors="rowErrors"
          :loaded="countLoaded"
          :loading="countLoading"
          :error="countError"
          :notice="countNotice"
          :saving="countSaving"
          :difference-count="diffs.length"
          @count="(id, text) => store.setCounted(id, text)"
          @save="store.saveCount()"
          @retry="store.loadCount()"
        />
      </div>

      <EntrySheet
        v-if="sheet?.kind === 'entry'"
        :candidates="candidates"
        :searching="candidatesLoading"
        :search-error="candidatesError"
        :target="entryTarget"
        :target-loading="targetLoading"
        :preset="sheet.preset !== null"
        :preset-choice-ids="sheet.preset?.choices.map((choice) => choice.choiceId) ?? []"
        :error="sheetError"
        :field-errors="sheetFieldErrors"
        :conflict="sheetConflict"
        :busy="saving"
        @search="store.searchCatalog($event)"
        @pick="store.pickCatalogItem($event)"
        @change="store.changeEntryItem()"
        @submit="submitEntry"
        @reload="reload"
        @close="closeSheet"
      />
      <AdjustSheet
        v-else-if="sheet?.kind === 'adjust'"
        :item="sheet.item"
        :error="sheetError"
        :field-errors="sheetFieldErrors"
        :conflict="sheetConflict"
        :busy="saving"
        @submit="submitAdjust"
        @reload="reload"
        @close="closeSheet"
      />
      <MinimumSheet
        v-else-if="sheet?.kind === 'minimum'"
        :item="sheet.item"
        :error="sheetError"
        :field-errors="sheetFieldErrors"
        :conflict="sheetConflict"
        :busy="saving"
        @submit="submitMinimum"
        @reload="reload"
        @close="closeSheet"
      />
      <RestockSheet
        v-else-if="sheet?.kind === 'restock'"
        :item="sheet.item"
        :suggested="store.suggestedRestock(sheet.item)"
        :info="restockInfo"
        :error="sheetError"
        :field-errors="sheetFieldErrors"
        :busy="saving"
        @submit="submitRestock"
        @close="closeSheet"
      />
      <MovementsSheet
        v-else-if="sheet?.kind === 'movements' && movementsOf"
        :item="sheet.item"
        :movements="movements"
        :loaded="movementsLoaded"
        :loading="movementsLoading"
        :error="movementsError"
        :has-more="movementsCursor !== undefined"
        :time-zone="timeZone"
        @load-more="store.loadMoreMovements()"
        @retry="store.retryMovements()"
        @close="closeSheet"
      />
    </template>
  </section>
</template>

<style scoped>
.estoque {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
/*
 * Contagem is a workshop screen (CountPage carries `enc-workshop`), but the tab row and the page around it stay
 * at admin sizes, so only the title takes the workshop's title size, at the widths where the tier applies.
 */
@media (max-width: 1023px) {
  .is-count :deep(.enc-page-header) {
    --enc-text-page: 28px;
  }
}
.panel {
  width: 100%;
}
.off {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
}
.notice {
  font-weight: 600;
}
.notice a {
  margin-left: 8px;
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
