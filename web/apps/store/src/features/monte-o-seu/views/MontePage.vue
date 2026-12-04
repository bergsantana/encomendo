<script setup lang="ts">
/**
 * MontePage is the `/monte` route: "Monte o seu" under a way back to the
 * page. A store that turned the section off sends the visitor to its page. A
 * store that first asks "{Serve em}" ("Qual a sua moto?") sends it there too,
 * with `?item=` kept: an ad for one item leads to `/monte?item={id}`, and the
 * home opens Monte o seu with that item once the question is answered (ADR 0043).
 */
import { watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { usePageStore } from '../../../stores/page'
import MonteOSeuView from './MonteOSeuView.vue'

const page = usePageStore()
const router = useRouter()
const route = useRoute()

watchEffect(() => {
  if (page.page !== null && !page.sections.build) void router.replace('/')
  else if (page.needsFits) void router.replace(typeof route.query.item === 'string' ? { path: '/', query: { item: route.query.item } } : '/')
})
</script>

<template>
  <div>
    <BackLink to="/" />
    <MonteOSeuView />
  </div>
</template>
