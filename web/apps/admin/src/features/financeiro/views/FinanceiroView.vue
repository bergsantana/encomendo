<script setup lang="ts">
/**
 * FinanceiroView is the owner's money view (`finance:read`, the Dono only), in
 * two sheets (admin v2): "A receber" (and "A devolver") on the left, the
 * balances of active orders whatever the period, and "Resultado do período" on
 * the right, which holds the period picker, what was received in it and the
 * margin of the orders handed over. Changing the period reads again and
 * replaces only the second sheet. Every figure is the server's; the route and
 * the menu hide the screen from other roles, and the API refuses them again.
 */
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted } from 'vue'

import MarginsTable from '../components/MarginsTable.vue'
import PeriodPicker from '../components/PeriodPicker.vue'
import ReceivedPanel from '../components/ReceivedPanel.vue'
import ToReceivePanel from '../components/ToReceivePanel.vue'
import { useFinanceStore } from '../store'

const store = useFinanceStore()
const { summary, balances, preset, from, to, loading, error } = storeToRefs(store)

onMounted(() => store.open())
</script>

<template>
  <section class="financeiro">
    <PageHeader title="Financeiro" />
    <p
      v-if="summary?.truncated ?? balances?.truncated"
      role="status"
      class="notice"
    >
      A loja tem mais pedidos do que o Financeiro lê de uma vez. "A receber", "A devolver" e as margens cobrem só parte dos pedidos.
    </p>

    <div class="layout">
      <div class="balances">
        <ToReceivePanel
          v-if="balances !== null"
          :to-receive="balances.toReceive"
          :to-refund="balances.toRefund"
        />
        <PageSection
          v-else
          aria-label="A receber"
          title="A receber"
          surface
        >
          <p class="muted">
            {{ loading ? 'Carregando os saldos…' : 'Os saldos aparecem quando o financeiro carregar.' }}
          </p>
        </PageSection>
      </div>

      <PageSection
        class="period"
        aria-label="Resultado do período"
        title="Resultado do período"
        surface
      >
        <p class="scope">
          Recebimentos e margem dos pedidos entregues.
        </p>
        <PeriodPicker
          :preset="preset"
          :from="from"
          :to="to"
          :error="error"
          @choose="store.choose($event)"
          @days="(start, end) => store.setDays(start, end)"
        />
        <BaseButton
          v-if="error"
          class="retry"
          @click="store.retry()"
        >
          Tentar de novo
        </BaseButton>
        <p
          v-else-if="summary === null && loading"
          class="muted"
        >
          Carregando o financeiro…
        </p>
        <template v-if="summary !== null">
          <ReceivedPanel :received="summary.received" />
          <MarginsTable
            :margins="summary.margins"
            :totals="summary.marginsTotal"
          />
        </template>
      </PageSection>
    </div>
  </section>
</template>

<style scoped>
.financeiro {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 16px;
}
/* A receber on the left, the period on the right (v2: 1.45fr to 1fr), top-aligned so a short sheet stays short. */
.layout {
  display: grid;
  grid-template-columns: minmax(0, 1.45fr) minmax(300px, 1fr);
  gap: 19px;
  align-items: start;
}
.balances {
  display: flex;
  flex-direction: column;
  gap: 19px;
  min-width: 0;
}
.retry {
  align-self: flex-start;
}
p {
  margin: 0;
}
.muted,
.scope {
  color: var(--enc-ink-secondary);
}
/* The scope line belongs to the title: it closes up the sheet's gap under the heading. */
.scope {
  margin-top: calc(var(--enc-space-1) - var(--enc-space-3));
}
.notice {
  padding: 8px 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  font-weight: 600;
}

/* Where the two columns stop fitting beside the 220 px menu (the order screen's 1100 px), the sheets stack in reading order. */
@media (max-width: 1100px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 640px) {
  .layout,
  .balances {
    gap: 13px;
  }
}
</style>
