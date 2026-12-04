<script setup lang="ts">
/**
 * PostingFeeSection is what the Admin sees of Configurações (`shipping:fee`
 * without `settings:write`): "Envio" with only "Remuneração por postagem"
 * (ADR 0040). It reads the fee alone, never the sender's CPF or CNPJ or
 * anything else of the settings; the API checks the permission on every call.
 */
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted } from 'vue'

import PostingFeeForm from './PostingFeeForm.vue'
import { useShippingSettingsStore } from './store'

const store = useShippingSettingsStore()
const { postingFee, postingFeeKey, loadError, feeSaving, feeError, feeFieldErrors, feeNotice, conflict } = storeToRefs(store)

onMounted(() => store.openPostingFee())
</script>

<template>
  <PageSection
    id="envio"
    title="Envio"
    aria-label="Envio"
  >
    <template v-if="loadError">
      <p
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton @click="store.openPostingFee()">
        Tentar de novo
      </BaseButton>
    </template>
    <p
      v-else-if="postingFee === null"
      class="muted"
    >
      Carregando o envio…
    </p>
    <PostingFeeForm
      v-else
      :key="`fee-${postingFeeKey}`"
      :fee="postingFee.postingFee"
      :saving="feeSaving"
      :notice="feeNotice"
      :error="feeError"
      :field-errors="feeFieldErrors"
      :conflict="conflict"
      @save="(draft) => store.savePostingFee(draft)"
      @reload="store.openPostingFee()"
    />
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
