<script setup lang="ts">
/**
 * SettingsView is Configurações, the owner's screen (`settings:write`): the
 * status list the store uses for new orders, the store defaults and, while
 * the server offers online payment, "Pagamento", "Envio" and "Anúncios". The
 * Admin (`shipping:fee` alone) gets only "Remuneração por postagem" under
 * "Envio" (ADR 0040), and nothing here reads what the Admin may not. Every
 * role that reads Anúncios (`ads:read`, ADR 0043) sees that section, with
 * buttons for the Dono only. It only composes the store's state; the API
 * checks the permission on every call.
 */
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted } from 'vue'

import AdsSection from '../ads/AdsSection.vue'
import DefaultsForm from '../components/DefaultsForm.vue'
import PaymentSection from '../payment/PaymentSection.vue'
import PostingFeeSection from '../shipping/PostingFeeSection.vue'
import ShippingSection from '../shipping/ShippingSection.vue'
import WorkflowChoice from '../components/WorkflowChoice.vue'
import { useSessionStore } from '../../../stores/session'
import { useSettingsStore } from '../store'

const store = useSettingsStore()
const {
  settings,
  workflows,
  stages,
  stageIssues,
  stagesError,
  stagesConflict,
  stagesNotice,
  loadError,
  formKey,
  choosingId,
  workflowNotice,
  workflowError,
  workflowConflict,
  saving,
  defaultsError,
  defaultsFieldErrors,
  defaultsNotice,
  defaultsConflict,
  payingChoice,
  payingError,
} = storeToRefs(store)

/** owner is the role that reads and changes the whole screen; any other role here sets only the fee. */
const session = useSessionStore()
const owner = computed(() => session.can('settings:write'))

onMounted(() => {
  if (owner.value) void store.open()
})
</script>

<template>
  <section class="settings">
    <PageHeader title="Configurações" />

    <template v-if="!owner">
      <PostingFeeSection v-if="session.can('shipping:fee')" />
      <AdsSection v-if="session.can('ads:read')" />
    </template>

    <template v-else>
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
        v-else-if="settings === null"
        class="muted"
      >
        Carregando as configurações…
      </p>

      <template v-if="settings !== null">
        <WorkflowChoice
          :workflows="workflows"
          :current-id="settings.statusWorkflow.id"
          :current-version="settings.statusWorkflow.version"
          :choosing-id="choosingId"
          :notice="workflowNotice"
          :error="workflowError"
          :conflict="workflowConflict"
          @choose="store.chooseWorkflow($event)"
          @reload="store.reload()"
        />

        <p
          v-if="defaultsNotice"
          role="status"
          class="notice"
        >
          {{ defaultsNotice }}
        </p>
        <DefaultsForm
          :key="formKey"
          :settings="settings"
          :stages="stages"
          :stage-issues="stageIssues"
          :stages-error="stagesError"
          :stages-notice="stagesNotice"
          :stages-conflict="stagesConflict"
          :saving="saving"
          :error="defaultsError"
          :field-errors="defaultsFieldErrors"
          :conflict="defaultsConflict"
          :choosing-pays="payingChoice"
          :pays-error="payingError"
          @choose-pays="store.choosePaysAtCheckout($event)"
          @save="(draft, rows) => store.saveDefaults(draft, rows)"
          @reload="store.reload()"
        />

        <PaymentSection />
        <ShippingSection />
        <AdsSection v-if="session.can('ads:read')" />
      </template>
    </template>
  </section>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-5);
}
.settings > .enc-button {
  align-self: flex-start;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.notice,
[role='alert'] {
  font-weight: 600;
}
</style>
