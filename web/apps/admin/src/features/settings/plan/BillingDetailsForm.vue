<script setup lang="ts">
/**
 * BillingDetailsForm is "Dados de cobrança": the name, CPF or CNPJ and e-mail
 * the Encomendo invoices are made for (charged by Asaas), and the acceptance of
 * the terms of the version the API names. It opens before the first plan is
 * confirmed and from "Alterar dados de cobrança". The document is kept masked
 * only (ADR 0049, C15): the saved one is shown masked and the field is empty, so
 * changing anything means typing it again. The draft is local; the store checks
 * it, sends it and hands back the refusals. A sheet on the phone.
 */
import type { BillingDetails } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput, DocumentField } from '@encomendo/ui'
import { reactive } from 'vue'

import { type DetailsDraft, detailsDraftOf } from './detailsForm'
import { paymentTermsUrl, storeTermsUrl } from './termsLinks'

const props = defineProps<{
  details: BillingDetails | undefined
  /** termsVersion is the terms version being accepted; `termsAccepted` the one already accepted (0 for none). */
  termsVersion: number
  termsAccepted: number
  busy: boolean
  /** error is the message above the form; `fieldErrors` the ones next to the fields. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
}>()

const emit = defineEmits<{
  submit: [draft: DetailsDraft]
  close: []
}>()

const draft = reactive<DetailsDraft>(detailsDraftOf(props.details, props.termsAccepted >= props.termsVersion))
</script>

<template>
  <BaseDialog
    title="Dados de cobrança"
    @close="emit('close')"
  >
    <form
      class="details"
      novalidate
      @submit.prevent="emit('submit', draft)"
    >
      <p>Usamos estes dados só para as faturas do Encomendo, cobradas pelo Asaas.</p>
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <BaseInput
        v-model="draft.name"
        label="Nome ou razão social"
        autocomplete="name"
        :error="fieldErrors.name ?? null"
      />
      <p
        v-if="details"
        class="muted"
      >
        Documento salvo: {{ details.document }}. Para alterar os dados, digite o documento de novo.
      </p>
      <DocumentField
        v-model="draft.document"
        :error="fieldErrors.document ?? fieldErrors['document.value'] ?? null"
      />
      <BaseInput
        v-model="draft.email"
        label="E-mail para as faturas"
        type="email"
        autocomplete="email"
        :error="fieldErrors.email ?? null"
      />
      <div class="terms">
        <label class="enc-check">
          <input
            v-model="draft.accepted"
            type="checkbox"
            :aria-invalid="fieldErrors.acceptedTerms ? 'true' : undefined"
          >
          <span>
            Li e aceito os
            <a
              :href="storeTermsUrl"
              target="_blank"
              rel="noopener"
            >Termos de uso</a>
            e os
            <a
              :href="paymentTermsUrl"
              target="_blank"
              rel="noopener"
            >Termos do pagamento online</a>
            (versão {{ termsVersion }}).
          </span>
        </label>
        <p
          v-if="fieldErrors.acceptedTerms"
          role="alert"
          class="error"
        >
          {{ fieldErrors.acceptedTerms }}
        </p>
      </div>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          {{ busy ? 'Salvando…' : 'Salvar dados' }}
        </BaseButton>
        <BaseButton @click="emit('close')">
          Cancelar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
</template>

<style scoped>
.details {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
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
.terms {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
