<script setup lang="ts">
/**
 * PlanView is Configurações › Plano (the Dono, `billing:manage`, ADR 0049):
 * where the subscription stands, the plan cards, the Dados de cobrança, the
 * invoices and "Cancelar assinatura". It is the one screen the Dono still
 * reaches while the store is suspended for not paying. While the server's
 * billing switch is off every route answers 404 and the screen says the plan is
 * not offered. It only composes the store's state and opens its dialogs; the
 * API checks the permission on every call, and every price, date and rate is
 * the backend's.
 */
import type { PlanChoice, PlanCycle, PlanOffer } from '@encomendo/api'
import { BaseButton, IconBan, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

import TermsDialog from '../payment/TermsDialog.vue'
import { paymentTerms } from '../payment/paymentTerms'
import BillingDetailsForm from './BillingDetailsForm.vue'
import CancelSubscriptionDialog from './CancelSubscriptionDialog.vue'
import InvoiceList from './InvoiceList.vue'
import PayInvoiceDialog from './PayInvoiceDialog.vue'
import PlanCards from './PlanCards.vue'
import PlanChangeDialog from './PlanChangeDialog.vue'
import PlanStatus from './PlanStatus.vue'
import StoreTermsDialog from './StoreTermsDialog.vue'
import { usePlanStore } from './store'

const store = usePlanStore()
const {
  billing,
  available,
  loadError,
  notice,
  error,
  busy,
  invoices,
  nextCursor,
  invoicesLoaded,
  invoicesError,
  loadingMoreInvoices,
  previewing,
  preview,
  previewError,
  loadingPreview,
  changing,
  changeError,
  detailsOpen,
  detailsBusy,
  detailsError,
  detailsFieldErrors,
  paying,
  paymentUrl,
  installmentsFor,
  lines,
  linesError,
  loadingLines,
  payError,
  cancelOpen,
  cancelError,
} = storeToRefs(store)

const cycle = ref<PlanCycle>('monthly')
/** reading is the terms text open from the Dados de cobrança, to read only. */
const reading = ref<'store' | 'payment' | null>(null)
/** termsChanged says the terms changed since the Dono accepted them: saving the Dados de cobrança again accepts the new ones; nothing stops meanwhile. */
const termsChanged = computed(() => billing.value !== null && billing.value.termsAccepted > 0 && billing.value.termsAccepted < billing.value.termsVersion)
const plans = ref<HTMLElement | null>(null)

/** current is the plan the cards mark "Seu plano": the one in force, or the one chosen for after the trial. */
const current = computed(() => {
  const view = billing.value
  if (view === null || view.state === 'cancelled') return null
  if (view.state === 'trialing') return view.pendingChange === undefined ? null : { plan: view.pendingChange.plan, cycle: view.pendingChange.cycle }
  return { plan: view.plan, cycle: view.cycle }
})
/** canCancel shows "Cancelar assinatura": every state but suspended and cancelled, while no cancel is marked yet. */
const canCancel = computed(() => billing.value !== null && billing.value.cancelOutcome !== undefined && billing.value.cancelOn === undefined && billing.value.state !== 'suspended' && billing.value.state !== 'cancelled')

function onVisible(): void {
  if (document.visibilityState === 'visible') void store.refresh()
}

onMounted(async () => {
  document.addEventListener('visibilitychange', onVisible)
  window.addEventListener('focus', onVisible)
  await store.open()
  if (billing.value !== null) cycle.value = billing.value.state === 'trialing' ? (billing.value.pendingChange?.cycle ?? 'monthly') : billing.value.cycle
})

onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onVisible)
  window.removeEventListener('focus', onVisible)
})

function choose(offer: PlanOffer): void {
  const choice: PlanChoice = { plan: offer.plan, cycle: offer.cycle, version: offer.version }
  void store.choose(choice)
}

async function showCards(): Promise<void> {
  plans.value?.scrollIntoView?.()
  await nextTick()
  plans.value?.querySelector<HTMLButtonElement>('button:not([disabled])')?.focus()
}
</script>

<template>
  <section class="plan">
    <PageHeader title="Plano">
      O plano da loja no Encomendo, as faturas e os dados de cobrança.
    </PageHeader>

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
      v-else-if="available === false"
      class="muted"
    >
      Os planos não estão disponíveis agora.
    </p>
    <p
      v-else-if="billing === null"
      class="muted"
    >
      Carregando o plano…
    </p>

    <template v-else>
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <p
        v-if="paying !== null"
        role="status"
        class="strong"
      >
        Abrindo a página do Asaas…
      </p>
      <p
        v-if="paymentUrl"
        class="muted"
      >
        Se a página do Asaas não abriu,
        <a
          :href="paymentUrl"
          target="_blank"
          rel="noopener"
        >abra a página do Asaas</a>.
      </p>
      <p
        v-if="error"
        role="alert"
        class="strong error"
      >
        {{ error }}
      </p>

      <PageSection
        title="Situação"
        surface
      >
        <PlanStatus
          :billing="billing"
          :busy="busy"
          @choose-plan="showCards"
          @pay="(invoice) => store.pay(invoice, { mode: 'any' })"
          @keep-plan="store.keepPlan()"
          @keep="store.keep()"
        />
      </PageSection>

      <PageSection
        id="planos"
        title="Planos"
        surface
      >
        <div ref="plans">
          <PlanCards
            v-model:cycle="cycle"
            :offers="billing.plans"
            :current="current"
            :trial="billing.state === 'trialing'"
            :cancel-pending="billing.cancelOn !== undefined && billing.state !== 'cancelled'"
            :busy="changing"
            @choose="choose"
          />
        </div>
      </PageSection>

      <PageSection
        title="Dados de cobrança"
        surface
      >
        <div class="details">
          <p
            v-if="termsChanged"
            role="status"
            class="strong"
          >
            Os termos de uso e do pagamento online mudaram (versão {{ billing.termsVersion }}). Leia e aceite para manter os dados de cobrança em dia.
          </p>
          <BaseButton
            v-if="termsChanged"
            variant="primary"
            @click="store.openDetails()"
          >
            Ler e aceitar
          </BaseButton>
          <template v-if="billing.details">
            <p>{{ billing.details.name }} · {{ billing.details.document }}</p>
            <p>{{ billing.details.email }}</p>
          </template>
          <p
            v-else
            class="muted"
          >
            Ainda não há dados de cobrança. Eles são pedidos antes do primeiro plano.
          </p>
          <BaseButton @click="store.openDetails()">
            {{ billing.details ? 'Alterar dados de cobrança' : 'Preencher dados de cobrança' }}
          </BaseButton>
        </div>
      </PageSection>

      <PageSection
        title="Faturas"
        surface
      >
        <InvoiceList
          :invoices="invoices"
          :loaded="invoicesLoaded"
          :paying="paying"
          :has-more="nextCursor !== undefined"
          :loading-more="loadingMoreInvoices"
          :error="invoicesError"
          @pay="(invoice) => store.pay(invoice, { mode: 'any' })"
          @installments="(invoice) => store.openInstallments(invoice)"
          @more="store.loadMoreInvoices()"
        />
      </PageSection>

      <div
        v-if="canCancel"
        class="cancel"
      >
        <BaseButton
          variant="quiet"
          @click="store.askCancel()"
        >
          <IconBan
            :size="16"
            aria-hidden="true"
          />
          Cancelar assinatura
        </BaseButton>
      </div>

      <PlanChangeDialog
        v-if="previewing"
        :choice="previewing"
        :billing="billing"
        :preview="preview"
        :loading="loadingPreview"
        :preview-error="previewError"
        :change-error="changeError"
        :changing="changing"
        @confirm="store.confirm(previewing)"
        @close="store.closePreview()"
      />
      <BillingDetailsForm
        v-if="detailsOpen"
        :details="billing.details"
        :terms-version="billing.termsVersion"
        :terms-accepted="billing.termsAccepted"
        :busy="detailsBusy"
        :error="detailsError"
        :field-errors="detailsFieldErrors"
        @submit="(draft) => store.saveDetails(draft)"
        @close="store.closeDetails()"
        @read="(terms) => (reading = terms)"
      />
      <StoreTermsDialog
        v-if="reading === 'store'"
        @close="reading = null"
      />
      <TermsDialog
        v-if="reading === 'payment'"
        :current="paymentTerms.version"
        :can-accept="false"
        :busy="false"
        @close="reading = null"
      />
      <PayInvoiceDialog
        v-if="installmentsFor"
        :lines="lines"
        :loading="loadingLines"
        :error="linesError ?? payError"
        :paying="paying !== null"
        @pay="(installments) => store.pay(installmentsFor!, { mode: 'card_installments', installments })"
        @close="store.closeInstallments()"
      />
      <CancelSubscriptionDialog
        v-if="cancelOpen"
        :billing="billing"
        :busy="busy"
        :error="cancelError"
        @confirm="store.cancel()"
        @close="store.closeCancel()"
      />
    </template>
  </section>
</template>

<style scoped>
.plan {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-5);
}
.plan > .enc-button {
  align-self: flex-start;
}
p {
  margin: 0;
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
.details {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
.cancel {
  display: flex;
}
@media (max-width: 640px) {
  .details > .enc-button {
    align-self: stretch;
  }
}
</style>
