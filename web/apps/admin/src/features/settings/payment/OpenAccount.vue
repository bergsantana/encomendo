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

import { formatFeeRate } from '../../../format'

import { type AccountDraft, companyTypes, emptyAccountDraft, isCompanyType } from './accountForm'

const props = defineProps<{
  busy: boolean
  /** feeBasisPoints is the store's Taxa do Encomendo for the terms step ("1%" by default, ADR 0048). */
  feeBasisPoints: number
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
    <p class="hint">
      Sem a conta aprovada, a página da loja fica no ar, mas não recebe pedidos.
    </p>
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
          O Encomendo cria uma conta no Asaas em nome da loja. Em cada pagamento online, {{ formatFeeRate(feeBasisPoints) }} fica com o Encomendo (Taxa do Encomendo); o restante, menos as tarifas do Asaas, é da loja.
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
.open {
  align-self: stretch;
}
.hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
/* The two steps sit side by side from 1100 px; the DOM order (Termos, then Dados da conta) is the reading order. */
.steps {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
  width: 100%;
}
.steps > .error,
.steps > .buttons {
  grid-column: 1 / -1;
}
.step,
.document {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
}
.step {
  padding: 19px 21px;
  /* A ring and no border, so the legend sits inside the sheet as its title (a border would cut through it). */
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
.document {
  padding: 0;
  border: 0;
}
@media (min-width: 1100px) {
  .steps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.step > :deep(.enc-field) {
  align-self: stretch;
}
/* Floated, the legend is an ordinary line of the sheet, so the sheet's top edge is not drawn through it. */
legend {
  float: left;
  width: 100%;
  margin-bottom: var(--enc-space-3);
  padding: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
legend + * {
  clear: both;
}
.document legend {
  margin-bottom: var(--enc-space-1);
  font-size: inherit;
  letter-spacing: normal;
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
  .step {
    padding: 13px 14px;
  }
  .buttons > .enc-button {
    width: 100%;
  }
}
</style>
