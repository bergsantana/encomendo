<script setup lang="ts">
/**
 * PrivacySettings is "Privacidade" in Configurações › Anúncios (ADR 0043, phase
 * 3): "Link da sua política de privacidade", optional, and "Ver o aviso da
 * loja", which opens the notice Encomendo serves at the store's `/privacidade`.
 * Every role that reads Anúncios sees it; only the Dono (`ads:connect`) can type
 * and "Salvar". Meta asks every lead form for a link, so a form ad uses the
 * store's own link or, without one, Encomendo's notice; a change applies to the
 * next "Formulário" ads only. The notice shows the store's WhatsApp, so a store
 * with neither a WhatsApp nor its own link is told what to fill in. The link and
 * the address of the notice are the server's.
 */
import { BaseButton, BaseInput, IconExternalLink, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted, ref, watch } from 'vue'

import { usePermission } from '../../../composables/usePermission'
import { useAdsPrivacyStore } from './privacyStore'

const store = useAdsPrivacyStore()
const { settings, loadError, notice, conflict, saving, error, fieldErrors } = storeToRefs(store)
const canConnect = usePermission('ads:connect')

/** typed is the link in the box; it starts from the saved one and follows a reload. */
const typed = ref('')
watch(
  () => settings.value?.privacyUrl,
  (saved) => (typed.value = saved ?? ''),
  { immediate: true },
)

onMounted(() => store.open())
</script>

<template>
  <PageSection
    v-if="settings !== null || loadError !== null"
    title="Privacidade"
    :level="3"
    surface
    aria-label="Privacidade"
  >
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

    <form
      v-else-if="settings !== null"
      class="form"
      novalidate
      @submit.prevent="store.save(typed)"
    >
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <div
        v-if="error"
        class="alert"
      >
        <p
          role="alert"
          class="strong error"
        >
          {{ error }}
        </p>
        <BaseButton
          v-if="conflict"
          @click="store.open()"
        >
          Recarregar
        </BaseButton>
      </div>

      <BaseInput
        v-model="typed"
        label="Link da sua política de privacidade"
        hint="Os anúncios com formulário levam a este link. Sem ele, usam o aviso que o Encomendo publica para a loja."
        inputmode="url"
        :disabled="!canConnect"
        :error="fieldErrors.privacyUrl ?? null"
      />

      <div class="buttons">
        <a
          class="notice-link"
          :href="settings.privacyPageUrl"
          target="_blank"
          rel="noopener"
        >
          <IconExternalLink
            :size="16"
            aria-hidden="true"
          />
          Ver o aviso da loja
        </a>
        <BaseButton
          v-if="canConnect"
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Salvar
        </BaseButton>
      </div>

      <p class="muted">
        Vale para os próximos anúncios com formulário. Os que já estão na Meta continuam com o link de antes.
      </p>
      <p
        v-if="settings.privacyPageNeedsWhatsapp && settings.privacyUrl === undefined"
        class="strong"
      >
        O aviso do Encomendo mostra o WhatsApp da loja. Informe o WhatsApp em Configurações para criar anúncios com formulário, ou use o seu próprio link.
      </p>
    </form>
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.form {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  max-width: 560px;
}
.form > :deep(.enc-field) {
  width: 100%;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
.alert,
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.notice-link {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  min-height: var(--enc-control-height);
}

@media (max-width: 640px) {
  .form {
    align-items: stretch;
  }
}
</style>
