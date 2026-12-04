<script setup lang="ts">
/**
 * ShippingSection is "Envio" in Configurações (the Dono, `settings:write`),
 * after "Pagamento": the Melhor Envio link, "Endereço de envio" with
 * "Declarar o valor dos produtos", "Remuneração por postagem" (ADR 0040) and
 * the "Tabela de frete". Back from Melhor
 * Envio the callback comes to this page with `?melhorEnvio=<outcome>#envio`:
 * the section shows that one message and drops the query. It composes the
 * store's state; the API checks the permission on every call.
 */
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { useSessionStore } from '../../../stores/session'
import { callbackMessage } from './callbackMessage'
import ConnectionCard from './ConnectionCard.vue'
import OriginForm from './OriginForm.vue'
import PostingFeeForm from './PostingFeeForm.vue'
import RulesEditor from './RulesEditor.vue'
import { useShippingSettingsStore } from './store'

const store = useShippingSettingsStore()
const {
  settings,
  connection,
  loadError,
  originKey,
  rulesKey,
  originSaving,
  originError,
  originFieldErrors,
  originNotice,
  rulesSaving,
  rulesError,
  rulesFieldErrors,
  rulesNotice,
  postingFee,
  postingFeeKey,
  feeSaving,
  feeError,
  feeFieldErrors,
  feeNotice,
  conflict,
  connectionNotice,
  connectionError,
  connecting,
  disconnecting,
} = storeToRefs(store)
const session = useSessionStore()
const route = useRoute()
const router = useRouter()

/** returned is the message of the way back from Melhor Envio, shown once. */
const returned = ref<{ text: string; ok: boolean } | null>(null)

onMounted(async () => {
  returned.value = callbackMessage(route.query.melhorEnvio)
  if (route.query.melhorEnvio !== undefined) {
    const rest = { ...route.query }
    delete rest.melhorEnvio
    await router.replace({ query: rest, hash: route.hash })
  }
  await store.open()
  // The page was opened at #envio before this section existed, so the browser had nothing to scroll to.
  if (route.hash === '#envio') document.getElementById('envio')?.scrollIntoView?.()
})
</script>

<template>
  <PageSection
    id="envio"
    title="Envio"
    aria-label="Envio"
  >
    <p
      v-if="returned"
      :role="returned.ok ? 'status' : 'alert'"
      class="returned"
      :class="{ error: !returned.ok }"
    >
      {{ returned.text }}
    </p>

    <template v-if="loadError">
      <p
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </template>
    <p
      v-else-if="settings === null"
      class="muted"
    >
      Carregando o envio…
    </p>

    <template v-else>
      <ConnectionCard
        v-if="session.can('shipping:connect')"
        :enabled="settings.melhorEnvioEnabled"
        :state="settings.connection.state"
        :connection="connection"
        :connecting="connecting"
        :disconnecting="disconnecting"
        :notice="connectionNotice"
        :error="connectionError"
        @connect="store.connect()"
        @disconnect="store.disconnect()"
      />
      <OriginForm
        :key="`origin-${originKey}`"
        :settings="settings"
        :saving="originSaving"
        :notice="originNotice"
        :error="originError"
        :field-errors="originFieldErrors"
        :conflict="conflict"
        @save="(draft) => store.saveOrigin(draft)"
        @reload="store.open()"
      />
      <PostingFeeForm
        v-if="postingFee"
        :key="`fee-${postingFeeKey}`"
        :fee="postingFee.postingFee"
        :saving="feeSaving"
        :notice="feeNotice"
        :error="feeError"
        :field-errors="feeFieldErrors"
        :conflict="conflict"
        @save="(draft) => store.savePostingFee(draft)"
        @reload="store.open()"
      />
      <RulesEditor
        :key="`rules-${rulesKey}`"
        :settings="settings"
        :saving="rulesSaving"
        :notice="rulesNotice"
        :error="rulesError"
        :field-errors="rulesFieldErrors"
        :conflict="conflict"
        @save="(rows) => store.saveRules(rows)"
        @reload="store.open()"
      />
    </template>
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.returned {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
