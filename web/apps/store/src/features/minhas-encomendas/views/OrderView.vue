<script setup lang="ts">
/**
 * OrderView is one order of Minhas encomendas at `/minhas-encomendas/{id}`:
 * the same tracking view as `/p/{token}`, which pays on the order's link
 * (no PIX key, ADR 0048) and has "Falar com a loja". It needs the session;
 * without one it goes to Entrar. An id that is not this account's is the
 * same "not found" as an unknown one.
 */
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { useClientStore } from '../../../stores/client'
import { useTrackingStore } from '../../tracking/store'
import { useSessionGuard } from '../useSessionGuard'
import TrackingDetail from '../../tracking/TrackingDetail.vue'

const route = useRoute()
const router = useRouter()
const client = useClientStore()
const tracking = useTrackingStore()

const id = computed(() => String(route.params.id ?? ''))

async function start(): Promise<void> {
  await client.ensureRestored()
  if (client.signedIn) {
    await tracking.loadById(id.value)
    return
  }
  if (!client.restoreFailed) await router.replace({ name: 'entrar', query: { volta: `/minhas-encomendas/${id.value}` } })
}
tracking.reset()
useSessionGuard(() => `/minhas-encomendas/${id.value}`)

async function retry(): Promise<void> {
  await client.retryRestore()
  await start()
}
void start()
</script>

<template>
  <div class="one">
    <RouterLink
      class="one__back"
      :to="{ name: 'minhas-encomendas' }"
    >
      Minhas encomendas
    </RouterLink>

    <section
      v-if="client.restoreFailed && !client.signedIn"
      class="one__failed"
    >
      <p role="alert">
        Sem conexão com o servidor. Confira a internet e tente de novo.
      </p>
      <BaseButton @click="retry">
        Tentar de novo
      </BaseButton>
    </section>
    <p
      v-else-if="tracking.status === 'loading' || tracking.status === 'idle'"
      role="status"
    >
      Carregando o pedido…
    </p>
    <p
      v-else-if="tracking.status === 'not_found'"
      role="alert"
    >
      Não achamos este pedido nas suas encomendas.
    </p>
    <section
      v-else-if="tracking.status === 'failed'"
      class="one__failed"
    >
      <p role="alert">
        {{ tracking.error }}
      </p>
      <BaseButton @click="tracking.loadById(id)">
        Tentar de novo
      </BaseButton>
    </section>
    <TrackingDetail
      v-else-if="tracking.tracking"
      :tracking="tracking.tracking"
    />
  </div>
</template>

<style scoped>
.one {
  display: grid;
  gap: 16px;
}
.one p {
  margin: 0;
}
.one__back {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  min-height: var(--enc-control-height, 48px);
  color: var(--enc-ink);
  font-weight: 600;
}
.one__failed {
  display: grid;
  gap: 12px;
  justify-items: start;
}
</style>
