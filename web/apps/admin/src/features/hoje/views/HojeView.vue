<script setup lang="ts">
/**
 * HojeView is the first screen: the store's day with four summary cards,
 * "Precisa de você" and "Próximas entregas". Every number and list is the
 * server's answer for today in the store's time zone; this screen only lays
 * it out. For the roles that buy it adds "Compras a enviar" and the
 * purchasing entries at the top of "Precisa de você", as the server sent them.
 * With Produção on it adds "Produção desta semana", and for the Dono and Admin
 * with Estoque on, "Estoque baixo" entries in "Precisa de você".
 */
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted } from 'vue'
import { RouterLink } from 'vue-router'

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
      <SummaryCards
        :counts="today.counts"
        :to-send="purchasing?.toSend ?? null"
        :production="production"
      />
      <NeedsYou
        :needs="today.needsYou"
        :purchasing="purchasing?.needs ?? []"
        :payments="payments"
        :reconnect="reconnect"
        :new-leads="newLeads"
        :low-stock="lowStock"
      />
      <UpcomingList :orders="today.upcoming" />
      <RouterLink
        class="all"
        :to="{ name: 'orders' }"
      >
        Ver todos os pedidos
      </RouterLink>
    </template>
  </section>
</template>

<style scoped>
.hoje {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-5);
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
.all {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  color: var(--enc-ink);
  font-weight: 600;
}
</style>
