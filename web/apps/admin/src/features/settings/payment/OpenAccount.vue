<script setup lang="ts">
/**
 * OpenAccount is Configurações › Pagamento for a store with no account: the
 * intro and "Receber pelo Asaas", then two steps. Step 1, "Termos", states the
 * Taxa do Encomendo and asks for "Li e aceito os termos" (with "Ler os
 * termos"). Step 2, "Dados da conta", is what Asaas requires, with a CPF/CNPJ
 * switch: a CPF asks "Data de nascimento", a CNPJ "Tipo de empresa". "Criar
 * conta no Asaas" is the screen's one primary button. The draft is local; the
 * store checks it, sends it and hands back the refusals.
 */
import { BaseButton, BaseInput, BaseSelect } from '@encomendo/ui'
import { computed, reactive, ref, useId } from 'vue'

import { type AccountDraft, companyTypes, emptyAccountDraft, isCompanyType } from './accountForm'

const props = defineProps<{
  busy: boolean
  /** error is the message above the form; `fieldErrors` the ones next to the fields. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
}>()

const emit = defineEmits<{
  submit: [draft: AccountDraft, accepted: boolean]
  readTerms: []
}>()

const started = ref(false)
const accepted = ref(false)
const draft = reactive<AccountDraft>(emptyAccountDraft())
const documentName = useId()
const termsHint = useId()

const documentLabel = computed(() => (draft.documentKind === 'cpf' ? 'CPF' : 'CNPJ'))
/** addressError is the server's single "address" refusal, shown on the CEP where the first missing piece of the address is. */
const addressError = computed(() => props.fieldErrors.postalCode ?? props.fieldErrors.address ?? null)


function chooseCompanyType(value: string): void {
  draft.companyType = isCompanyType(value) ? value : ''
}
</script>

<template>
  <div class="open">
    <p>Receba Pix e cartão pela página da loja e por link de pagamento. O dinheiro cai na conta da loja no Asaas.</p>
    <BaseButton
      v-if="!started"
      variant="primary"
      @click="started = true"
    >
      Receber pelo Asaas
    </BaseButton>

    <form
      v-else
      class="steps"
      novalidate
      @submit.prevent="emit('submit', draft, accepted)"
    >
      <div
        v-if="error"
        class="error"
        role="alert"
      >
        {{ error }}
      </div>

      <fieldset class="step">
        <legend>Termos</legend>
        <p :id="termsHint">
          O Encomendo cria uma conta no Asaas em nome da loja. Em cada pagamento online, 1% fica com o Encomendo (Taxa do Encomendo); o restante, menos as tarifas do Asaas, é da loja.
        </p>
        <label class="enc-check">
          <input
            v-model="accepted"
            type="checkbox"
            :aria-describedby="termsHint"
            :aria-invalid="fieldErrors.terms ? 'true' : undefined"
          >
          Li e aceito os termos
        </label>
        <p
          v-if="fieldErrors.terms"
          role="alert"
          class="error"
        >
          {{ fieldErrors.terms }}
        </p>
        <BaseButton
          variant="quiet"
          @click="emit('readTerms')"
        >
          Ler os termos
        </BaseButton>
      </fieldset>

      <fieldset class="step">
        <legend>Dados da conta</legend>
        <BaseInput
          v-model="draft.name"
          label="Nome ou razão social"
          autocomplete="name"
          :error="fieldErrors.name ?? null"
        />
        <BaseInput
          v-model="draft.email"
          label="E-mail"
          type="email"
          hint="O Asaas envia o acesso da conta para este e-mail."
          autocomplete="email"
          :error="fieldErrors.email ?? null"
        />
        <fieldset class="document">
          <legend>CPF ou CNPJ</legend>
          <label class="enc-check">
            <input
              v-model="draft.documentKind"
              type="radio"
              :name="documentName"
              value="cpf"
            >
            Pessoa física (CPF)
          </label>
          <label class="enc-check">
            <input
              v-model="draft.documentKind"
              type="radio"
              :name="documentName"
              value="cnpj"
            >
            Empresa (CNPJ)
          </label>
        </fieldset>
        <BaseInput
          v-model="draft.document"
          :label="documentLabel"
          inputmode="numeric"
          :error="fieldErrors.cpfCnpj ?? null"
        />
        <BaseInput
          v-if="draft.documentKind === 'cpf'"
          v-model="draft.birthDate"
          label="Data de nascimento"
          type="date"
          :error="fieldErrors.birthDate ?? null"
        />
        <BaseSelect
          v-else
          :model-value="draft.companyType"
          label="Tipo de empresa"
          :options="[{ value: '', label: 'Escolha' }, ...companyTypes]"
          :error="fieldErrors.companyType ?? null"
          @update:model-value="chooseCompanyType"
        />
        <BaseInput
          v-model="draft.mobilePhone"
          label="Celular"
          inputmode="tel"
          autocomplete="tel"
          :error="fieldErrors.mobilePhone ?? null"
        />
        <BaseInput
          v-model="draft.postalCode"
          label="CEP"
          inputmode="numeric"
          autocomplete="postal-code"
          :error="addressError"
        />
        <BaseInput
          v-model="draft.street"
          label="Rua"
          autocomplete="address-line1"
          :error="fieldErrors.street ?? null"
        />
        <BaseInput
          v-model="draft.number"
          label="Número"
          :error="fieldErrors.number ?? null"
        />
        <BaseInput
          v-model="draft.complement"
          label="Complemento"
          :error="fieldErrors.complement ?? null"
        />
        <BaseInput
          v-model="draft.district"
          label="Bairro"
          :error="fieldErrors.district ?? null"
        />
        <BaseInput
          v-model="draft.income"
          label="Renda ou faturamento mensal"
          inputmode="decimal"
          :error="fieldErrors.incomeCents ?? null"
        />
      </fieldset>

      <div class="buttons">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          {{ busy ? 'Criando a conta…' : 'Criar conta no Asaas' }}
        </BaseButton>
      </div>
    </form>
  </div>
</template>

<style scoped>
.open {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
}
.steps {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
  max-width: 560px;
}
.step,
.document {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
  padding: var(--enc-space-3) var(--enc-space-4) var(--enc-space-4);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
.document {
  padding: 0;
  border: 0;
}
.step > :deep(.enc-field) {
  align-self: stretch;
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
p {
  margin: 0;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

/* Phone: "Criar conta no Asaas" is as wide as the screen. */
@media (max-width: 640px) {
  .steps {
    max-width: none;
  }
  .buttons > .enc-button {
    width: 100%;
  }
}
</style>
