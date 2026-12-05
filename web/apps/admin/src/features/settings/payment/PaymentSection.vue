<script setup lang="ts">
/**
 * PaymentSection is "Pagamento" in Configurações (the Dono, `payment:account`):
 * no account yet, the intro and the two steps; with one, its state, the
 * settings of an approved account and the Taxa do Encomendo. While the
 * server's Asaas switch is off the API answers 404 and the section is not
 * drawn at all. It composes the store's state; the API checks the permission
 * on every call, and the Dono is the only role that opens Configurações.
 */
import { BaseButton, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onMounted, ref } from 'vue'

import PaysAtCheckoutSuggestion from '../components/PaysAtCheckoutSuggestion.vue'
import { usePermission } from '../../../composables/usePermission'
import { useSettingsStore } from '../store'
import AccountOptions from './AccountOptions.vue'
import AccountStatus from './AccountStatus.vue'
import FeeSummary from './FeeSummary.vue'
import OpenAccount from './OpenAccount.vue'
import { usePaymentStore } from './store'
import TermsDialog from './TermsDialog.vue'
import UnlinkAccount from './UnlinkAccount.vue'

const store = usePaymentStore()
const { account, available, loadError, busy, notice, error, thisMonth, months, monthsError, createBusy, createError, createFieldErrors, unlinking, unlinkRefusal } = storeToRefs(store)
// Only the Dono unlinks; the API checks it too (ADR 0047).
const canUnlink = usePermission('payment:account')

const terms = ref(false)
// The suggestion to pay at checkout is also here, once the account is approved (ADR 0046).
const settingsStore = useSettingsStore()
const { settings, payingChoice, payingError } = storeToRefs(settingsStore)

onMounted(() => store.open())

async function acceptTerms(): Promise<void> {
  if (await store.acceptTerms()) terms.value = false
}
</script>

<template>
  <PageSection
    v-if="available !== false"
    id="pagamento"
    title="Pagamento"
    aria-label="Pagamento"
  >
    <p
      v-if="loadError"
      role="alert"
      class="error"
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
      v-else-if="account === null"
      class="muted"
    >
      Carregando o pagamento…
    </p>

    <template v-else>
      <p
        v-if="notice"
        role="status"
        class="notice"
      >
        {{ notice }}
      </p>
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>

      <OpenAccount
        v-if="!account.exists"
        :busy="createBusy"
        :error="createError"
        :field-errors="createFieldErrors"
        @submit="(draft, accepted) => store.createAccount(draft, accepted)"
        @read-terms="terms = true"
      />

      <template v-else>
        <div
          v-if="account.needsTerms"
          class="banner"
        >
          <p>Os termos do pagamento online mudaram. Leia e aceite para continuar recebendo.</p>
          <BaseButton @click="terms = true">
            Ler e aceitar
          </BaseButton>
        </div>
        <div class="sheets">
          <AccountStatus
            :account="account"
            :busy="busy"
            @refresh="store.refresh()"
          />
          <template v-if="account.approved">
            <PaysAtCheckoutSuggestion
              v-if="settings?.paysAtCheckoutSuggested === true"
              :busy="payingChoice"
              :error="payingError"
              @choose="settingsStore.choosePaysAtCheckout($event)"
            />
            <AccountOptions
              :account="account"
              :busy="busy"
              @installment-cost="store.chooseInstallmentCost($event)"
              @anticipation="store.setAnticipation($event)"
            />
            <FeeSummary
              :this-month="thisMonth"
              :months="months"
              :months-error="monthsError"
              :currency="account.minimum.currency"
              @open-months="store.openMonths()"
            />
          </template>
        </div>
        <UnlinkAccount
          v-if="canUnlink"
          :busy="unlinking"
          :refusal="unlinkRefusal"
          @unlink="store.unlink()"
          @dismiss="store.dismissUnlinkRefusal()"
        />
      </template>

      <TermsDialog
        v-if="terms"
        :current="account.termsCurrent"
        :can-accept="account.exists && account.needsTerms"
        :busy="busy"
        @accept="acceptTerms"
        @close="terms = false"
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
.notice,
.error {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
/* The sheets of an account sit two to a row from 1100 px, in reading order. */
.sheets {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
}
.sheets > :deep(.suggestion) {
  grid-column: 1 / -1;
}
@media (min-width: 1100px) {
  .sheets {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-status-waiting-text);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
  font-weight: 600;
}
</style>
