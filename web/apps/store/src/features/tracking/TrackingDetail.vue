<script setup lang="ts">
/**
 * TrackingDetail is the order as its client sees it, for `/p/{token}` and for
 * one order of Minhas encomendas: the number, the date or "Aguardando o
 * sinal", how it is received, the steps, the items, the payment with the PIX
 * key while the sinal is due, and "Falar com a loja". It shows only what the
 * API sends a client: never a supplier, a cost or an alert. The slot holds
 * what a screen adds under it ("Adicionar às minhas encomendas").
 */
import type { StoreTracking } from '@encomendo/api'
import { formatWeekdayDate, PaymentBlock, safeWhatsappUrl, TrackingItems, TrackingSteps } from '@encomendo/storefront'
import { computed, ref } from 'vue'

import { copyText } from '../../clipboard'
import StoreMark from '../../components/StoreMark.vue'
import { useStoreSlug } from '../../siteContext'
import { logoSrc } from './storeLogo'

const props = defineProps<{
  tracking: StoreTracking
}>()

const slug = useStoreSlug()
const order = computed(() => props.tracking.order)
const whatsapp = computed(() => safeWhatsappUrl(props.tracking.whatsappUrl))
const logo = computed(() => logoSrc(order.value.store, slug))
const pickupWords = computed(() => (order.value.pickupAddress ? `Retirada na loja: ${order.value.pickupAddress}` : 'Retirada na loja'))
const keyCopied = ref(false)
const copyFailed = ref(false)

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
    <PaymentBlock
      :totals="{ total: order.total, paid: order.paid, balanceDue: order.balanceDue }"
      :deposit="order.depositDue"
      :pix="tracking.pix"
      :copied="keyCopied"
      @copy-key="copyKey"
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
