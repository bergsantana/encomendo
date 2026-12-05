<script setup lang="ts">
/**
 * TrackingDetail is the order as its client sees it, for `/p/{token}` and for
 * one order of Minhas encomendas: the number, the date or "Aguardando o
 * sinal", how it is received, the steps, the items, the amounts (Total, Pago,
 * Falta), the payment step while the store takes online payments (or, with
 * `payViaLink`, "Pague pelo link do pedido que a loja enviou."), and "Falar
 * com a loja". There is no PIX key: Asaas is the only way to pay (ADR 0048),
 * and a store that does not take online payments shows the amounts with
 * "Falar com a loja". It shows only what the API sends a client: never a
 * supplier, a cost or an alert. The slot holds what a screen adds under it
 * ("Adicionar às minhas encomendas").
 *
 * An order awaiting its payment at checkout (ADR 0046; every store page order
 * since ADR 0048) shows "Aguardando pagamento" in place of its steps and its
 * date until it is paid, with the deadline and the payment step. If the
 * system cancelled it unpaid it says why, and what became of a payment that
 * came after.
 */
import type { StoreTracking } from '@encomendo/api'
import { AwaitingPayment, checkoutLabel, formatDeadline, formatMoney, formatWeekdayDate, PaymentBlock, safeWhatsappUrl, TrackingItems, TrackingShipments, TrackingSteps } from '@encomendo/storefront'
import { computed, ref, watch } from 'vue'

import { copyText } from '../../clipboard'
import StoreMark from '../../components/StoreMark.vue'
import { useStoreSlug } from '../../siteContext'
import PaymentPanel from '../payment/PaymentPanel.vue'
import { usePaymentStore } from '../payment/store'
import { logoSrc, storeHref } from './storeLogo'

const props = defineProps<{
  tracking: StoreTracking
  /**
   * paymentToken is the order's tracking token, which pays an order online
   * (ADR 0039). A view that has none, such as one order of Minhas encomendas,
   * leaves it out: the client pays on the order's link.
   */
  paymentToken?: string
}>()

const emit = defineEmits<{
  /** paid says an online payment was recorded: the screen reads the order again. */
  paid: []
}>()

const payment = usePaymentStore()
// Read in setup, not on mount, so the first paint never shows the sinal block of the wrong flow.
// Two sources, not one array: the order is read again after a payment, and that must not read the block again.
watch(
  [() => props.paymentToken, () => props.tracking.order.cancelled],
  ([token, cancelled]) => {
    payment.reset()
    void payment.load(cancelled ? null : (token ?? null))
  },
  { immediate: true },
)

const slug = useStoreSlug()
const order = computed(() => props.tracking.order)
/** payViaLink is Minhas encomendas of a store that takes online payment: the client pays on the link the store sent. */
const payViaLink = computed(() => props.tracking.payViaLink === true)
/** checkout is the term of an order paid when it is made: waiting for its payment, or cancelled unpaid. */
const checkout = computed(() => order.value.checkout)
/** wholeOrder says the payment asked is the whole order, so it reads "Total do pedido" and never "Sinal" (ADR 0048 choice D). */
const wholeOrder = computed(() => checkout.value?.wholeOrder === true)
const awaitingPayment = computed(() => checkout.value?.state === 'awaiting')
const expired = computed(() => checkout.value?.state === 'expired')
/**
 * sinalDue is what an order made before ADR 0048 (no checkout term) still
 * owes as its sinal while no online payment is open, so the client sees what
 * to settle with the store; the amount is the API's `depositDue`.
 */
const sinalDue = computed(() => (!order.value.cancelled && order.value.awaitingDeposit && checkout.value === undefined && (payment.notOffered || payment.failed) ? order.value.depositDue : undefined))
const backToStore = computed(() => storeHref(order.value.store, slug))
/** lateWords is what became of a payment the client made after the cancel; the system gives it back on its own. */
const lateWords = computed(() => {
  switch (checkout.value?.latePayment) {
    case 'refunding':
      return 'Recebemos o seu pagamento depois do cancelamento. Ele está sendo devolvido.'
    case 'refunded':
      return 'Pagamento devolvido. O valor volta pela mesma forma de pagamento.'
    case 'store_refunds':
      return 'Recebemos o seu pagamento depois do cancelamento. A loja vai devolver o valor.'
    default:
      return null
  }
})
const whatsapp = computed(() => safeWhatsappUrl(props.tracking.whatsappUrl))
const logo = computed(() => logoSrc(order.value.store, slug))
const pickupWords = computed(() => (order.value.pickupAddress ? `Retirada na loja: ${order.value.pickupAddress}` : 'Retirada na loja'))
const shipments = computed(() => order.value.shipments ?? [])
const codeCopied = ref(false)
const codeCopyFailed = ref(false)

async function copyCode(code: string): Promise<void> {
  const worked = await copyText(code)
  codeCopied.value = worked
  codeCopyFailed.value = !worked
}

</script>

<template>
  <article class="order">
    <StoreMark
      :name="order.store.name"
      :logo-url="logo"
    />
    <h2 class="order__title">
      Pedido <span class="enc-code">{{ order.number }}</span>
    </h2>

    <template v-if="!order.cancelled">
      <section
        v-if="awaitingPayment && checkout"
        class="order__awaiting"
      >
        <p class="order__awaiting-status">
          <AwaitingPayment />
        </p>
        <p>Pague até {{ formatDeadline(checkout.expiresAt) }} para confirmar o pedido. Sem o pagamento, o pedido é cancelado.</p>
        <p class="order__awaiting-due">
          {{ checkoutLabel(checkout.kind, wholeOrder) }}: <strong class="enc-number">{{ formatMoney(checkout.amount) }}</strong>
        </p>
      </section>
      <p
        v-else-if="order.awaitingDeposit"
        class="order__date"
      >
        Aguardando o sinal. A data é confirmada quando a loja recebe o sinal.
      </p>
      <p
        v-else-if="order.deliveryDate"
        class="order__date"
      >
        Entrega prevista: <strong>{{ formatWeekdayDate(order.deliveryDate) }}</strong>
      </p>
      <p
        v-if="order.handover === 'pickup'"
        class="order__handover"
      >
        {{ pickupWords }}
      </p>
      <p
        v-else
        class="order__handover"
      >
        Entrega no endereço combinado
      </p>
    </template>

    <TrackingSteps
      v-if="!awaitingPayment"
      :steps="order.steps"
      :cancelled="order.cancelled"
    />
    <section
      v-if="expired"
      class="order__expired"
    >
      <p>O pagamento não foi feito em 24 horas, e o pedido foi cancelado. Para comprar, faça um novo pedido.</p>
      <p
        v-if="lateWords"
        role="status"
      >
        {{ lateWords }}
      </p>
      <RouterLink
        v-if="backToStore.kind === 'route'"
        class="order__talk"
        :to="{ name: 'home' }"
      >
        Voltar à loja
      </RouterLink>
      <a
        v-else-if="backToStore.kind === 'link'"
        class="order__talk"
        :href="backToStore.href"
      >Voltar à loja</a>
    </section>
    <TrackingItems :items="order.items" />
    <TrackingShipments
      v-if="shipments.length > 0"
      :shipments="shipments"
      :copied="codeCopied"
      @copy="copyCode"
    />
    <p
      v-if="codeCopyFailed"
      role="alert"
    >
      Não foi possível copiar. Selecione o código e copie.
    </p>
    <PaymentBlock
      :totals="{ total: order.total, paid: order.paid, balanceDue: order.balanceDue }"
      :freight="order.freight"
      :shipping="order.shipping"
      :pay-via-link="payViaLink"
      :sinal-due="sinalDue"
    />
    <PaymentPanel
      :token="order.cancelled ? null : (paymentToken ?? null)"
      :order-document="tracking.orderDocument"
      :checkout="awaitingPayment ? checkout : undefined"
      :whole-order="wholeOrder"
      @paid="emit('paid')"
    />

    <a
      v-if="whatsapp"
      class="order__talk"
      :href="whatsapp"
      target="_blank"
      rel="noopener noreferrer"
    >Falar com a loja</a>

    <slot />
  </article>
</template>

<style scoped>
.order {
  display: grid;
  gap: 16px;
}
.order__title {
  margin: 0;
  font-size: 1.5rem;
}
.order__date,
.order__handover {
  margin: 0;
}
.order__awaiting,
.order__expired {
  display: grid;
  gap: 8px;
  justify-items: start;
}
.order__awaiting > *,
.order__expired > * {
  margin: 0;
}
.order__talk {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
