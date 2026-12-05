<script setup lang="ts">
/**
 * AdsSection is "Anúncios" in Configurações (`ads:read`, ADR 0043): the Meta
 * connection and, for the Dono (`ads:connect`), the way to connect, choose
 * the Page, the ad account and the dataset, and disconnect. Everyone else
 * reads the state without buttons. Under it, "Privacidade" holds the store's own
 * privacy link for the lead forms (every role reads, the Dono saves), and
 * "WhatsApp para campanhas" holds the store's WhatsApp account for campaigns
 * (phase 5). Back from Meta the callback comes to this
 * page with `?meta=<outcome>#anuncios`: the section shows that one message
 * and drops the query. With the server's `META_ENABLED` off the API answers
 * 404 and nothing is drawn. A plan without Anúncios (Básico, ADR 0049) shows
 * only the upsell: the Dono is offered the plans, everyone else is told to talk
 * to the Dono. It composes the store's state; the API checks the
 * permission on every call.
 */
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, nextTick, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { useSessionStore } from '../../../stores/session'
import PlanUpsell from '../plan/PlanUpsell.vue'
import { callbackMessage } from './callbackMessage'
import MetaAssetsForm from './MetaAssetsForm.vue'
import MetaConnectionCard from './MetaConnectionCard.vue'
import PrivacySettings from './PrivacySettings.vue'
import { useAdsSettingsStore } from './store'
import WhatsAppSection from './WhatsAppSection.vue'

const store = useAdsSettingsStore()
const { connection, available, loadError, planGated, assets, assetsError, replacing, choosing, choiceSaving, choiceError, choiceFieldErrors, notice, actionError, connecting, disconnecting } = storeToRefs(store)
const session = useSessionStore()
const route = useRoute()
const router = useRouter()

const canConnect = computed(() => session.can('ads:connect'))
/** returned is the message of the way back from Meta, shown once. */
const returned = ref<{ text: string; ok: boolean } | null>(null)

onMounted(async () => {
  returned.value = callbackMessage(route.query.meta)
  if (route.query.meta !== undefined) {
    const rest = { ...route.query }
    delete rest.meta
    await router.replace({ query: rest, hash: route.hash })
  }
  await store.open()
  // The page was opened at #anuncios before this section existed, so the browser had nothing to scroll to.
  await nextTick()
  if (route.hash === '#anuncios') document.getElementById('anuncios')?.scrollIntoView?.()
})
</script>

<template>
  <PageSection
    v-if="available && (connection !== null || loadError !== null || planGated)"
    id="anuncios"
    title="Anúncios"
    aria-label="Anúncios"
  >
    <PlanUpsell v-if="planGated" />
    <p
      v-if="returned"
      :role="returned.ok ? 'status' : 'alert'"
      class="strong"
      :class="{ error: !returned.ok }"
    >
      {{ returned.text }}
    </p>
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

    <div
      v-else-if="connection !== null"
      class="sheets"
    >
      <PageSection
        title="Conta da Meta"
        :level="3"
        surface
      >
        <MetaAssetsForm
          v-if="choosing && canConnect"
          :assets="assets"
          :assets-error="assetsError"
          :current="connection"
          :saving="choiceSaving"
          :error="choiceError"
          :field-errors="choiceFieldErrors"
          :cancellable="replacing"
          @save="(draft) => store.saveChoice(draft)"
          @cancel="store.keep()"
          @retry="store.loadAssets()"
        />
        <MetaConnectionCard
          v-else
          :connection="connection"
          :can-connect="canConnect"
          :connecting="connecting"
          :disconnecting="disconnecting"
          @connect="store.connect()"
          @replace="store.replace()"
          @disconnect="store.disconnect()"
        />
      </PageSection>
      <PrivacySettings />
      <WhatsAppSection />
    </div>
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
/* Conta da Meta, Privacidade and WhatsApp para campanhas are sheets, two to a row from 1100 px in reading order. */
.sheets {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
}
@media (min-width: 1100px) {
  .sheets {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
</style>
