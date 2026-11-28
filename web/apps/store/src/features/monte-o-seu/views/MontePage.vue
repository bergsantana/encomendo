<script setup lang="ts">
/**
 * MontePage is the `/monte` route: "Monte o seu" under a way back to the
 * page. A store that turned the section off sends the visitor to its page.
 */
import { watchEffect } from 'vue'
import { useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { usePageStore } from '../../../stores/page'
import MonteOSeuView from './MonteOSeuView.vue'

const page = usePageStore()
const router = useRouter()

watchEffect(() => {
  if (page.page !== null && !page.sections.build) void router.replace('/')
  else if (page.needsFits) void router.replace('/')
})
</script>

<template>
  <div>
    <BackLink to="/" />
    <MonteOSeuView />
  </div>
</template>
