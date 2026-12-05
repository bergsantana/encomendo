<script setup lang="ts">
/**
 * HojeView is the first screen: the store's day, starting with what needs
 * attention ("Precisa de você"), then "Próximas entregas", with the four summary
 * cards as a quieter column beside them (below them on a narrow screen;
 * admin v2). Every number and list is the server's answer for today in the
 * store's time zone; this screen only lays it out. For the roles that buy it adds "Compras a enviar" and the
 * purchasing entries at the top of "Precisa de você", as the server sent them.
 * With Produção on it adds "Produção desta semana", and for the Dono and Admin
 * with Estoque on, "Estoque baixo" entries in "Precisa de você".
 */
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted } from 'vue'

import { formatLongDay } from '../../../format'
import NeedsYou from '../components/NeedsYou.vue'
import SummaryCards from '../components/SummaryCards.vue'
import UpcomingList from '../components/UpcomingList.vue'
import { useHojeStore } from '../store'

const store = useHojeStore()
const { today, purchasing, production, lowStock, payments, newLeads, reconnect, loading, loadError } = storeToRefs(store)

onMounted(() => store.open())
</script>

<template>
  <section class="hoje">
    <PageHeader title="Hoje">
      <template
        v-if="today !== null"
        #default
      >
        {{ formatLongDay(today.today) }}
      </template>
    </PageHeader>
    <p
      v-if="loadError"
      role="alert"
    >
      {{ loadError }}
    </p>
    <BaseButton
      v-if="loadError"
      @click="store.open()"
    >
      Tentar de novo
    </BaseButton>
    <p
      v-else-if="today === null && loading"
      class="muted"
    >
      Carregando o resumo de hoje…
    </p>

    <template v-if="today !== null">
      <p
        v-if="today.truncated"
        role="status"
        class="notice"
      >
        Mostrando só os 500 pedidos ativos com entrega mais próxima. Os números e os avisos desta tela cobrem só esses pedidos.
      </p>
      <div class="layout">
        <div class="layout__main">
          <NeedsYou
            :needs="today.needsYou"
            :purchasing="purchasing?.needs ?? []"
            :payments="payments"
            :reconnect="reconnect"
            :new-leads="newLeads"
            :low-stock="lowStock"
          />
          <UpcomingList :orders="today.upcoming" />
        </div>
        <SummaryCards
          :counts="today.counts"
          :to-send="purchasing?.toSend ?? null"
          :production="production"
        />
      </div>
    </template>
  </section>
</template>

<style scoped>
.hoje {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
.hoje > button {
  align-self: flex-start;
}
.muted {
  color: var(--enc-ink-secondary);
}
[role='alert'] {
  font-weight: 600;
  color: var(--enc-status-alert-text);
}
.notice {
  padding: var(--enc-space-2) var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  font-weight: 600;
}
/*
 * The work first, the counts beside it: where there is room (the 220 px menu
 * takes its share, so the 700 px the deliveries table needs plus the 280 px
 * column start at 1281 px) the schedule and the workload stay in view together;
 * below that everything stacks in reading order.
 */
.layout {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
}
.layout__main {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  min-width: 0;
}
@media (min-width: 1281px) {
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 280px;
    gap: var(--enc-space-5);
    align-items: start;
  }
}
@media (max-width: 640px) {
  .layout,
  .layout__main {
    gap: var(--enc-space-3);
  }
}
</style>
