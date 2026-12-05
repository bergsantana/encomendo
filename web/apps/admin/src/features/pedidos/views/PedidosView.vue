<script setup lang="ts">
/**
 * PedidosView is the order list: tabs by status, search, "Só com alerta"
 * and "Novo pedido". Every role that reads orders (`order:read`) opens it;
 * "Novo pedido" needs `order:write`. A link can preset the list (Hoje's
 * cards do): `?status={key}`, `?scope=handed_over` or `cancelled`, and
 * `?phase={phase}`, `?alert=true` and `?origin=store`; the address follows the tab and the alert filter, so a reload
 * lands on the same list. In admin v2 the search and filters sit on the ground
 * above one sheet that holds the tabs and the table; at phone width the sheet
 * steps aside and each order is its own card. The default list leaves out the store page orders
 * still awaiting their payment at checkout; the chip "Aguardando pagamento"
 * (`?scope=awaiting_payment`) lists them (ADR 0046).
 */
import { BaseButton, IconClock, isPhase, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import OrdersToolbar from '../components/OrdersToolbar.vue'
import OrderTable from '../components/OrderTable.vue'
import StatusTabs from '../components/StatusTabs.vue'
import { activeTab, awaitingPaymentTab, cancelledTab, handedOverTab, statusTabId, tabElementId, usePedidosStore } from '../store'

const store = usePedidosStore()
const { items, tabs, hasMore, loading, loaded, loadFailed, error, tab, query, alertOnly, storeOnly, phase, phaseLabel } = storeToRefs(store)
const canWrite = usePermission('order:write')
const route = useRoute()
const router = useRouter()

/** tabFromQuery turns the address into a tab: a status key, or the scope of "Entregues" and "Cancelados". */
function tabFromQuery(): string {
  const { status, scope } = route.query
  if (typeof status === 'string' && status !== '') return statusTabId(status)
  if (scope === 'handed_over') return handedOverTab
  if (scope === 'cancelled') return cancelledTab
  if (scope === 'awaiting_payment') return awaitingPaymentTab
  return activeTab
}

/** phaseFromQuery reads `?phase=` when it names a known phase. */
function phaseFromQuery() {
  const { phase: asked } = route.query
  return typeof asked === 'string' && isPhase(asked) ? asked : undefined
}

/** queryForState is the address of the list as it stands. */
function queryForState(): Record<string, string> {
  const query: Record<string, string> = {}
  if (tab.value.startsWith('status:')) query.status = tab.value.slice('status:'.length)
  else if (tab.value === handedOverTab || tab.value === cancelledTab || tab.value === awaitingPaymentTab) query.scope = tab.value
  if (phase.value !== undefined) query.phase = phase.value
  if (alertOnly.value) query.alert = 'true'
  if (storeOnly.value) query.origin = 'store'
  return query
}

async function openFromAddress(): Promise<void> {
  await store.open({ tab: tabFromQuery(), phase: phaseFromQuery(), alertOnly: route.query.alert === 'true' || route.query.alert === '1', storeOnly: route.query.origin === 'store' })
}

onMounted(openFromAddress)

// A link into Pedidos while the list is open (Hoje's cards) presets it again.
watch(
  () => route.fullPath,
  () => {
    const wanted = JSON.stringify(Object.entries(queryForState()).sort())
    const asked = JSON.stringify(Object.entries(route.query).sort())
    if (route.name === 'orders' && wanted !== asked) void openFromAddress()
  },
)

async function refresh(): Promise<void> {
  await store.reload()
  await router.replace({ name: 'orders', query: queryForState() })
}

const selectedTab = computed({
  get: () => tab.value,
  set: (id: string) => {
    tab.value = id
    phase.value = undefined
    void refresh()
  },
})

const noFilter = (): boolean => query.value.trim() === '' && !alertOnly.value && !storeOnly.value && phase.value === undefined && tab.value === activeTab
/** onlyTheChip is true when only the chip narrows the list: nothing typed, no alert, no "Da loja". */
const onlyTheChip = (): boolean => query.value.trim() === '' && !alertOnly.value && !storeOnly.value && phase.value === undefined
const empty = computed(() => loaded.value && items.value.length === 0 && !error.value && noFilter())

/** awaiting is true while the chip "Aguardando pagamento" is the open list. */
const awaiting = computed(() => tab.value === awaitingPaymentTab)

/** toggleAwaiting opens the list of orders waiting for their payment, or goes back to "Ativos". */
function toggleAwaiting(): void {
  selectedTab.value = awaiting.value ? activeTab : awaitingPaymentTab
}

async function clearPhase(): Promise<void> {
  await store.clearPhase()
  await router.replace({ name: 'orders', query: queryForState() })
}

function newOrder(): void {
  void router.push({ name: 'new-order' })
}
</script>

<template>
  <section class="pedidos">
    <PageHeader title="Pedidos" />

    <OrdersToolbar
      v-model:query="query"
      v-model:alert-only="alertOnly"
      v-model:store-only="storeOnly"
      :can-write="canWrite && !empty"
      @search="refresh"
      @new-order="newOrder"
    />

    <div class="sheet">
      <StatusTabs
        v-model="selectedTab"
        :tabs="tabs"
      />

      <div class="chips">
        <button
          :id="tabElementId(awaitingPaymentTab)"
          type="button"
          class="awaiting-chip"
          :aria-pressed="awaiting"
          @click="toggleAwaiting"
        >
          <IconClock
            :size="16"
            stroke-width="2"
            aria-hidden="true"
          />
          Aguardando pagamento
        </button>
        <button
          v-if="phase !== undefined && phaseLabel"
          type="button"
          class="chip"
          :aria-label="`Tirar o filtro ${phaseLabel}`"
          @click="clearPhase"
        >
          {{ phaseLabel }} ×
        </button>
      </div>
      <p
        v-if="awaiting"
        class="muted"
      >
        Pedidos da loja que o cliente ainda não pagou. Não entram em Hoje, Compras nem Produção, e são cancelados sozinhos em 24 horas.
      </p>

      <div
        id="orders-panel"
        class="panel"
        role="tabpanel"
        :aria-labelledby="tabElementId(tab)"
      >
        <p
          v-if="error"
          role="alert"
        >
          {{ error }}
        </p>
        <BaseButton
          v-if="loadFailed"
          @click="store.reload()"
        >
          Tentar de novo
        </BaseButton>

        <OrderTable
          v-if="items.length > 0"
          :items="items"
        />
        <p
          v-else-if="(loading || !loaded) && !error"
          class="muted"
        >
          Carregando os pedidos…
        </p>
        <template v-else-if="!error">
          <p class="muted">
            {{ empty ? 'Nenhum pedido ainda.' : awaiting && onlyTheChip() ? 'Nenhum pedido aguardando pagamento.' : 'Nenhum pedido encontrado.' }}
          </p>
          <BaseButton
            v-if="empty && canWrite"
            variant="primary"
            @click="newOrder"
          >
            Novo pedido
          </BaseButton>
        </template>
        <BaseButton
          v-if="hasMore"
          :disabled="loading"
          @click="store.loadMore()"
        >
          Carregar mais
        </BaseButton>
      </div>
    </div>
  </section>
</template>

<style scoped>
.pedidos {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-4);
}
/*
 * Admin v2: the tabs, the chips and the table share one sheet on the ground.
 * The table's first and last cells meet the sheet's padding, so the rows run
 * edge to edge inside it.
 */
.sheet {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  padding: 0 21px 13px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.panel {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
  min-width: 0;
}
.panel > :is(table, p, button) {
  max-width: 100%;
}
.panel > table {
  align-self: stretch;
}
p {
  margin: 0;
}
[role='alert'] {
  font-weight: 600;
}
.chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
.chip,
.awaiting-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  min-height: var(--enc-control-height);
  padding: 0 12px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-badge);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.awaiting-chip[aria-pressed='true'] {
  box-shadow: inset 0 0 0 2px var(--enc-ink);
}
.muted {
  color: var(--enc-ink-secondary);
}

/* Phone: the sheet steps aside, so each order card is the sheet and the tabs and chips sit on the ground. */
@media (max-width: 640px) {
  .pedidos {
    gap: var(--enc-space-3);
  }
  .sheet {
    padding: 0;
    border: 0;
    border-radius: 0;
    background: none;
  }
  .panel {
    align-items: stretch;
  }
}
</style>
