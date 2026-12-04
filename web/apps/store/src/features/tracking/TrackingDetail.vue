<script setup lang="ts">
/**
 * TrackingDetail is the order as its client sees it, for `/p/{token}` and for
 * one order of Minhas encomendas: the number, the date or "Aguardando o
 * sinal", how it is received, the steps, the items, the payment with the PIX
 * key while the sinal is due (or, with `payViaLink`, "Pague pelo link do pedido
 * que a loja enviou."), and "Falar com a loja". It shows only what the
 * API sends a client: never a supplier, a cost or an alert. The slot holds
 * what a screen adds under it ("Adicionar às minhas encomendas").
 */
import type { StoreTracking } from '@encomendo/api'
import { formatWeekdayDate, PaymentBlock, safeWhatsappUrl, TrackingItems, TrackingShipments, TrackingSteps } from '@encomendo/storefront'
import { computed, ref, watch } from 'vue'

import { copyText } from '../../clipboard'
import StoreMark from '../../components/StoreMark.vue'
import { useStoreSlug } from '../../siteContext'
import PaymentPanel from '../payment/PaymentPanel.vue'
import { usePaymentStore } from '../payment/store'
import { logoSrc } from './storeLogo'

const props = defineProps<{
  tracking: StoreTracking
  /**
   * paymentToken is the order's tracking token, which pays an order online
   * (ADR 0039). A view that has none, such as one order of Minhas encomendas
   * until step 10.10 gives it a way to pay, leaves it out and keeps the PIX key.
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
    void payment.load(cancelled ? null : (token ?? null), { hasKey: props.tracking.pix !== undefined })
  },
  { immediate: true },
)

const slug = useStoreSlug()
const order = computed(() => props.tracking.order)
/** payViaLink is Minhas encomendas of a store that takes online payment: the client pays on the link the store sent, and the page names no PIX key. */
const payViaLink = computed(() => props.tracking.payViaLink === true)
const whatsapp = computed(() => safeWhatsappUrl(props.tracking.whatsappUrl))
const logo = computed(() => logoSrc(order.value.store, slug))
const pickupWords = computed(() => (order.value.pickupAddress ? `Retirada na loja: ${order.value.pickupAddress}` : 'Retirada na loja'))
const shipments = computed(() => order.value.shipments ?? [])
const keyCopied = ref(false)
const copyFailed = ref(false)
const codeCopied = ref(false)
const codeCopyFailed = ref(false)

async function copyCode(code: string): Promise<void> {
  const worked = await copyText(code)
  codeCopied.value = worked
  codeCopyFailed.value = !worked
}

async function copyKey(key: string): Promise<void> {
  const worked = await copyText(key)
  keyCopied.value = worked
  copyFailed.value = !worked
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
      <p
        v-if="order.awaitingDeposit"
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
      :steps="order.steps"
      :cancelled="order.cancelled"
    />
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
      :deposit="payment.manual ? order.depositDue : null"
      :pix="payViaLink ? undefined : tracking.pix"
      :pay-via-link="payViaLink"
      :copied="keyCopied"
      @copy-key="copyKey"
    />
    <PaymentPanel
      :token="order.cancelled ? null : (paymentToken ?? null)"
      :order-document="tracking.orderDocument"
      @paid="emit('paid')"
    />
    <p
      v-if="copyFailed"
      role="alert"
    >
      Não foi possível copiar. Selecione o texto e copie.
    </p>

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
