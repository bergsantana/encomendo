<script setup lang="ts">
/**
 * OrderFormView is "Novo pedido" and "Alterar pedido P-0231" (the same form
 * on two addresses). It composes the customer, the lines, "Entrega" and
 * "Valores", each its own sheet (admin v2), and "Resumo", which is only what
 * the quote answered. "Resumo", the approval and the buttons are the review
 * column: sticky beside the sheets on a wide screen, after them on a narrow
 * one, so the summary always comes before the action that commits the order. Saving a
 * new order ends in "Pedido P-0231 criado." with the tracking link and
 * "Enviar pelo WhatsApp"; changing a paid order asks for "O cliente aprovou a
 * mudança" first. Leaving with edits asks "Descartar as alterações?". With
 * `?interessado={id}` ("Criar pedido" on an Interessado, ADR 0043) it says
 * whom the order is for and starts "Novo cliente" with their name and WhatsApp.
 */
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, RouterLink, useRoute, useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { useWordsStore } from '../../../words'
import DiscardQuestion from '../../catalogo/components/DiscardQuestion.vue'
import CatalogPicker from '../components/CatalogPicker.vue'
import ChangeSummary from '../components/ChangeSummary.vue'
import CustomerPicker from '../components/CustomerPicker.vue'
import LineEditor from '../components/LineEditor.vue'
import QuoteSummary from '../components/QuoteSummary.vue'
import ShippingQuotePanel from '../components/ShippingQuotePanel.vue'
import TermsFields from '../components/TermsFields.vue'
import { useOrderFormStore } from '../formStore'

const { words } = storeToRefs(useWordsStore())

const store = useOrderFormStore()
const {
  order,
  loading,
  loadError,
  settings,
  customer,
  newCustomer,
  orderDocument,
  lead,
  leadError,
  prefill,
  needsDocument,
  chosenDocument,
  documentFieldError,
  draft,
  kits,
  items,
  quote,
  quoting,
  quoteError,
  archivedNames,
  needsApproval,
  canManage,
  saving,
  formError,
  fieldErrors,
  conflict,
  created,
  changed,
  notice,
  dirty,
  customerResults,
  customerSearching,
  customerError,
  customerFieldErrors,
  catalogResults,
  catalogSearching,
  catalogError,
  hasOpenCharge,
  shippingQuote,
  shippingCalculating,
  shippingError,
  shippingName,
  shippingStale,
  freightAdjustedFrom,
  canCalculateShipping,
  pick,
} = storeToRefs(store)
const route = useRoute()
const router = useRouter()
/** owner is the Dono, the only role that connects Melhor Envio; the lines about the connection differ for the others. */
const owner = usePermission('shipping:connect')

const changing = computed(() => route.name === 'change-order')
const orderId = (): string => String(route.params.orderId ?? '')

async function start(): Promise<void> {
  if (changing.value) await store.startChange(orderId())
  else await store.startNew(typeof route.query.interessado === 'string' ? route.query.interessado : undefined)
}

onMounted(start)
onBeforeUnmount(() => store.stop())
watch(() => route.fullPath, () => void start())

/** closedMessage says why an order past the point of change cannot be changed. */
const closedMessage = computed(() => {
  const phase = order.value?.status.phase
  if (phase === 'handed_over' || phase === 'cancelled') return 'Este pedido já foi entregue ou cancelado.'
  return `Este pedido já está em ${words.value.assembly} e não pode mais ser alterado.`
})

/**
 * lockedForStaff is true for a paid or discounted order opened by a role
 * without `order:manage`: only the owner and admins change it (ADR 0030).
 */
const lockedForStaff = computed(() => {
  const current = order.value
  if (current === null || canManage.value) return false
  return current.editable === 'approval' || current.discount.cents > 0
})

const title = computed(() => (changing.value && order.value !== null ? `Alterar pedido ${order.value.number}` : 'Novo pedido'))

// ---- The catalog dialogs ----

const picking = ref<'kits' | 'items' | null>(null)

async function choose(id: string): Promise<void> {
  const added = picking.value === 'kits' ? await store.addKit(id) : await store.addItem(id)
  if (added) picking.value = null
}

// ---- Leaving with edits ----

const asking = ref(false)
let answer: ((leave: boolean) => void) | null = null

onBeforeRouteLeave(() => {
  if (!dirty.value) return true
  asking.value = true
  return new Promise<boolean>((resolve) => {
    answer = resolve
  })
})

function settle(leave: boolean): void {
  asking.value = false
  answer?.(leave)
  answer = null
}

function cancel(): void {
  void router.push({ name: order.value === null ? 'orders' : 'order', params: order.value === null ? {} : { orderId: order.value.id } })
}

function quotedLine(index: number) {
  return quote.value?.lines[index]
}

</script>

<template>
  <section class="order-form">
    <PageHeader :title="title" />

    <p
      v-if="loading"
      class="muted"
    >
      Carregando o pedido…
    </p>
    <template v-else-if="loadError">
      <p role="alert">
        {{ loadError }}
      </p>
      <BaseButton @click="start">
        Tentar de novo
      </BaseButton>
    </template>

    <!-- After creating -->
    <div
      v-else-if="created"
      class="done"
    >
      <p role="status">
        Pedido {{ created.order.number }} criado.
      </p>
      <p
        v-if="notice"
        role="alert"
      >
        {{ notice }}
      </p>
      <p v-if="created.trackingUrl">
        Link de acompanhamento: <span class="link-text">{{ created.trackingUrl }}</span>
      </p>
      <div class="buttons">
        <BaseButton
          variant="primary"
          @click="store.sendTracking()"
        >
          Enviar pelo WhatsApp
        </BaseButton>
        <RouterLink
          :to="{ name: 'order', params: { orderId: created.order.id } }"
          class="link-button"
        >
          Abrir pedido
        </RouterLink>
        <RouterLink
          :to="{ name: 'orders' }"
          class="link-button"
        >
          Voltar para Pedidos
        </RouterLink>
      </div>
    </div>

    <!-- After changing -->
    <div
      v-else-if="changed && order"
      class="done"
    >
      <p role="status">
        Pedido alterado.
      </p>
      <ChangeSummary
        v-if="changed.change.paid"
        :order="order"
        :quote="null"
        :changed="changed"
      />
      <div class="buttons">
        <BaseButton
          v-if="changed.whatsappUrl"
          variant="primary"
          @click="store.openChangeMessage()"
        >
          Avisar o cliente pelo WhatsApp
        </BaseButton>
        <RouterLink
          :to="{ name: 'order', params: { orderId: changed.order.id } }"
          class="link-button"
        >
          Abrir pedido
        </RouterLink>
      </div>
    </div>

    <!-- A change that cannot be made -->
    <div
      v-else-if="changing && order && order.editable === 'closed'"
      class="done"
    >
      <p role="alert">
        {{ closedMessage }}
      </p>
      <RouterLink
        :to="{ name: 'order', params: { orderId: order.id } }"
        class="link-button"
      >
        Abrir pedido
      </RouterLink>
    </div>
    <div
      v-else-if="changing && lockedForStaff && order"
      class="done"
    >
      <p role="alert">
        Só o Dono ou um Admin altera um pedido com pagamento ou desconto.
      </p>
      <RouterLink
        :to="{ name: 'order', params: { orderId: order.id } }"
        class="link-button"
      >
        Abrir pedido
      </RouterLink>
    </div>

    <form
      v-else
      class="form"
      novalidate
      @submit.prevent="store.save(false)"
    >
      <DiscardQuestion
        v-if="asking"
        @keep="settle(false)"
        @discard="settle(true)"
      />

      <!-- The groups, in the order the order is built: customer, items, delivery, terms. -->
      <div class="form__groups">
        <p
          v-if="needsApproval"
          class="notice"
        >
          Este pedido já tem pagamento. Combine a mudança com o cliente antes de salvar.
        </p>

        <p
          v-if="lead"
          class="notice"
        >
          Pedido para o interessado {{ lead.name }}.{{ lead.status === 'converted' ? '' : ' Ao salvar, ele passa para Virou pedido.' }}
        </p>
        <p
          v-if="leadError"
          role="alert"
          class="error"
        >
          {{ leadError }}
        </p>

        <CustomerPicker
          v-model:document="orderDocument"
          :chosen="customer ?? newCustomer"
          :prefill="prefill"
          :chosen-document="chosenDocument"
          :asks-document="needsDocument"
          :document-error="documentFieldError"
          :locked="changing"
          :results="customerResults"
          :searching="customerSearching"
          :error="customerError"
          :field-errors="customerFieldErrors"
          :order-error="fieldErrors.customer ?? null"
          @search="store.searchCustomers($event)"
          @choose="store.chooseCustomer($event)"
          @clear="store.clearCustomer()"
          @create="(name, phone, document) => store.useNewCustomer(name, phone, document)"
        />

        <PageSection
          class="lines"
          title="Itens"
          surface
        >
          <p
            v-if="fieldErrors.lines"
            class="error"
          >
            {{ fieldErrors.lines }}
          </p>
          <ul
            v-if="draft.lines.length > 0"
            class="line-list"
          >
            <LineEditor
              v-for="(line, index) in draft.lines"
              :key="line.key"
              :line="line"
              :kit="kits[line.catalogId]"
              :items="items"
              :quoted="quotedLine(index)"
              :errors="fieldErrors"
              :archived-names="archivedNames"
              @quantity="line.quantity = $event"
              @swap="(itemId, withItemId) => store.swap(line.key, itemId, withItemId)"
              @choose="(itemId, option, choiceId) => store.choose(line.key, itemId, option, choiceId)"
              @remove="store.removeLine(line.key)"
            />
          </ul>
          <div class="buttons">
            <BaseButton @click="picking = 'kits'">
              Adicionar kit
            </BaseButton>
            <BaseButton @click="picking = 'items'">
              Adicionar item
            </BaseButton>
          </div>
        </PageSection>

        <TermsFields
          v-model="draft.terms"
          :addresses="customer?.addresses ?? []"
          :can-manage="canManage"
          :defaults="settings"
          :errors="fieldErrors"
        >
          <template #shipping>
            <ShippingQuotePanel
              :quote="shippingQuote"
              :calculating="shippingCalculating"
              :error="shippingError"
              :can-calculate="canCalculateShipping"
              :picked-id="pick?.optionId ?? null"
              :chosen-name="shippingName"
              :adjusted-from="freightAdjustedFrom"
              :stale="shippingStale"
              :freight-text="draft.terms.freight"
              :currency="settings?.currency ?? 'BRL'"
              :owner="owner"
              @calculate="store.calculateShipping()"
              @choose="store.chooseShipping($event)"
              @keep="store.keepShipping()"
            />
          </template>
        </TermsFields>

        <ChangeSummary
          v-if="order && needsApproval"
          :order="order"
          :quote="quote"
          :changed="null"
        />
      </div>

      <!-- The review and the commit: the quote, the approval and the buttons stay together (sticky beside the groups on a wide screen, after them on a phone). -->
      <div class="form__review">
        <p
          v-if="order && hasOpenCharge"
          class="open-charge"
          role="status"
        >
          Este pedido tem cobrança aberta. Ao salvar, ela é cancelada e o link para de funcionar.
        </p>
        <QuoteSummary
          :quote="quote"
          :quoting="quoting"
          :error="quoteError"
        />

        <label
          v-if="needsApproval"
          class="enc-check approval"
        >
          <input
            v-model="draft.customerApproved"
            type="checkbox"
            :aria-invalid="fieldErrors.approval ? 'true' : undefined"
            :aria-describedby="fieldErrors.approval ? 'approval-error' : undefined"
          >
          O cliente aprovou a mudança
        </label>
        <p
          v-if="fieldErrors.approval"
          id="approval-error"
          role="alert"
          class="error"
        >
          {{ fieldErrors.approval }}
        </p>

        <div
          v-if="formError"
          class="alert"
          role="alert"
        >
          <p>{{ formError }}</p>
          <BaseButton
            v-if="conflict"
            @click="store.reload()"
          >
            Recarregar
          </BaseButton>
        </div>

        <div class="actions">
          <template v-if="changing">
            <BaseButton
              variant="primary"
              type="submit"
              :disabled="saving"
            >
              Salvar alterações
            </BaseButton>
          </template>
          <template v-else>
            <BaseButton
              variant="primary"
              :disabled="saving"
              @click="store.save(true)"
            >
              Salvar e enviar ao cliente
            </BaseButton>
            <BaseButton
              type="submit"
              :disabled="saving"
            >
              Salvar rascunho
            </BaseButton>
          </template>
          <BaseButton
            variant="quiet"
            @click="cancel"
          >
            Cancelar
          </BaseButton>
        </div>
      </div>
    </form>

    <CatalogPicker
      v-if="picking"
      :what="picking"
      :kits="catalogResults.kits"
      :items="catalogResults.items"
      :searching="catalogSearching"
      :error="catalogError"
      @search="store.searchCatalog(picking, $event)"
      @choose="choose"
      @close="picking = null"
    />
  </section>
</template>

<style scoped>
.order-form {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-4);
}
.open-charge {
  margin: 0;
  padding: var(--enc-space-2) var(--enc-space-3);
  border: 1px solid var(--enc-status-waiting-text);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
  font-weight: 600;
}
/* The form is the groups, then the review: one column in reading order, and two side by side where they fit. */
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
}
.form__groups,
.form__review {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  min-width: 0;
}
/* After creating or changing: one sheet with what happened and what to do next. */
.done {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
  box-sizing: border-box;
  width: 100%;
  max-width: 720px;
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.line-list {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error,
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.notice {
  padding: var(--enc-space-2) var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
}
.actions {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--enc-space-2);
}
.link-text {
  font-family: var(--enc-font-mono);
  overflow-wrap: anywhere;
}
.link-button {
  display: inline-flex;
  align-items: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}

/*
 * Where the two columns fit (the 220 px menu takes its share, as on the order
 * screen): the groups on the left and the review on the right, sticky, so the
 * total, the sinal and the promised date stay in view while items are added.
 * The review is after the groups in the DOM, so a stacked screen reads in the
 * same order.
 */
@media (min-width: 1101px) {
  .form {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 320px;
    gap: var(--enc-space-5);
    align-items: start;
  }
  .form__review {
    position: sticky;
    top: var(--enc-space-5);
  }
}
/* On a short window the review can be taller than the screen: it scrolls with the form, so its buttons are never out of reach. */
@media (min-width: 1101px) and (max-height: 760px) {
  .form__review {
    position: static;
  }
}

/* Between a phone and the two-column layout the buttons sit in a row, not as wide as the screen. */
@media (min-width: 641px) and (max-width: 1100px) {
  .actions {
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
  }
}

/* Phone: one column; the done sheet's links fill it. */
@media (max-width: 640px) {
  .done {
    align-items: stretch;
    padding: 13px 14px;
  }
  .form,
  .form__groups,
  .form__review {
    gap: var(--enc-space-3);
  }
  .link-button {
    justify-content: center;
  }
  .buttons :deep(.enc-button) {
    flex: 1 1 auto;
  }
}
</style>
