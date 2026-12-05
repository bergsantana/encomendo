<script setup lang="ts">
/**
 * WhatsAppSection is "WhatsApp para campanhas" in Configurações › Anúncios (ADR
 * 0043, phase 5), under the Meta connection and apart from it: a store may have
 * either one. Every role that reads Anúncios (`ads:read`) sees the state; only
 * the Dono (`ads:connect`) connects and disconnects. With WhatsApp campaigns off
 * on the server the API answers 404 and nothing is drawn. It composes the
 * store's state; the API checks the permission on every call.
 */
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted } from 'vue'

import { usePermission } from '../../../composables/usePermission'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import WhatsAppCard from './WhatsAppCard.vue'
import { useWhatsAppStore } from './whatsappStore'

const store = useWhatsAppStore()
const { account, available, loadError, notice, actionError, connecting, waiting, disconnecting } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const canConnect = usePermission('ads:connect')

onMounted(() => store.open())
</script>

<template>
  <PageSection
    v-if="available && (account !== null || loadError !== null)"
    title="WhatsApp para campanhas"
    :level="3"
    surface
    aria-label="WhatsApp para campanhas"
  >
    <p
      v-if="notice"
      role="status"
      class="strong"
    >
      {{ notice }}
    </p>
    <p
      v-if="actionError"
      role="alert"
      class="strong error"
    >
      {{ actionError }}
    </p>

    <template v-if="loadError">
      <p
        role="alert"
        class="strong error"
      >
        {{ loadError }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </template>
    <WhatsAppCard
      v-else-if="account !== null"
      :account="account"
      :can-connect="canConnect"
      :connecting="connecting"
      :waiting="waiting"
      :disconnecting="disconnecting"
      :time-zone="timeZone"
      @connect="store.connect()"
      @disconnect="store.disconnect()"
    />
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
</style>
