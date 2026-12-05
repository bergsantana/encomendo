<script setup lang="ts">
/**
 * App is the admin root. Whenever the session ends, on any screen, it leaves
 * for login with a full page load, so no store keeps data the next session
 * should not see. Only an expired session comes back to the same page after
 * signing in; after a logout, or when another tab's login took over the
 * cookie, the next person starts on Hoje. A suspended store (ADR 0022) leaves
 * for the store picker instead, which says why. A store that turns out to be
 * unpaid while a screen is open (a call answered `tenant_unpaid`, ADR 0049)
 * keeps the session: the Dono goes to Plano and everyone else to the blocking
 * screen, as the router would have sent them on a fresh load.
 */
import { storeToRefs } from 'pinia'
import { watch } from 'vue'
import { RouterView, useRoute, useRouter } from 'vue-router'

import { loadPage } from './pageLoad'
import { unpaidDestination } from './router/guards'
import { pathWithoutFragment } from './router/redirect'
import { useSessionStore } from './stores/session'

const session = useSessionStore()
const { ended, tenantUnpaid } = storeToRefs(session)
const route = useRoute()
const router = useRouter()

watch(ended, (reason) => {
  // A switch leaves through the store picker, which knows where to go.
  if (reason === null || reason === 'switched') return
  if (reason === 'suspended') {
    loadPage(router.resolve({ name: 'stores', query: { suspended: '1' } }).href)
    return
  }
  const query = reason === 'expired' ? { redirect: pathWithoutFragment(route.fullPath) } : {}
  loadPage(router.resolve({ name: 'login', query }).href)
})

watch(tenantUnpaid, (unpaid) => {
  if (!unpaid) return
  const target = unpaidDestination(route, true, session.can('billing:manage'), { home: 'hoje', plan: 'plan', blocked: 'unpaid' })
  if (target !== null) void router.replace({ name: target })
})
</script>

<template>
  <RouterView />
</template>
